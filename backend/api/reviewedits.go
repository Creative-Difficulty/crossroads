package api

// Reviewers fixing a project's demo link, screenshot and category, or moving
// it between the software and hardware queues, so a ship that only needs a
// better link doesn't have to be rejected and shipped again, and the review
// queues and their filters stay right.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/projectkind"
	"github.com/scherepi/crossroads-backend/respond"
)

// reviewerEditProject is PATCH /review/projects/{id}
// {"demo_url": "https://...", "screenshot_url": "https://...", "category": "game", "hardware": false}:
// anyone who can review changes a shipped project's demo link, screenshot
// or category, or moves it to the other queue, even while it's in review.
// Fields left out aren't changed; none can be emptied. Moving it clears the
// category; one moved to hardware gets "cad" if its repo is only CAD, and one
// moved to software has to be given one, which it needs to ship. Once a ship
// of it has its final approval, or it was hard-rejected, it can't be moved and its
// category can't change (projectkind.TypeFixed). A move takes the whole
// project and its ship in review (INTERNALS.md, "Project kinds").
// Each change goes on the timeline of the project's latest ship as a comment
// the maker sees, saying what it was before, and a move as a note
// (moveMessage). Not a review: it isn't paid.
func (a *API) reviewerEditProject(w http.ResponseWriter, r *http.Request) {
	reviewer := auth.User(r.Context())
	if p := permissionsOf(reviewer); !p.any() {
		respond.Error(w, http.StatusForbidden, "Only reviewers can change a project's details.")
		return
	}
	id, ok := idParam(w, r, "projectID")
	if !ok {
		return
	}
	var body struct {
		DemoURL        *string `json:"demo_url"`
		ScreenshotURL  *string `json:"screenshot_url"`
		Category       *string `json:"category"`
		Hardware       *bool   `json:"hardware"`
		FirstName      *string `json:"first_name"`
		LastName       *string `json:"last_name"`
		ResetLegalName bool    `json:"reset_legal_name"`
	}
	if !decode(w, r, &body) {
		return
	}
	nameChanged := body.ResetLegalName || body.FirstName != nil || body.LastName != nil
	var legalFirst, legalLast string
	if nameChanged {
		if !permissionsOf(reviewer).HQReview {
			respond.Error(w, http.StatusForbidden, "Only HQ reviewers can change a maker's legal name.")
			return
		}
		if body.ResetLegalName && (body.FirstName != nil || body.LastName != nil) {
			respond.Error(w, http.StatusUnprocessableEntity, "Send either reset_legal_name or a new legal name, not both.")
			return
		}
		if !body.ResetLegalName {
			if body.FirstName == nil || body.LastName == nil {
				respond.Error(w, http.StatusUnprocessableEntity, "Send both first_name and last_name.")
				return
			}
			var ok bool
			if legalFirst, ok = auth.CleanName(*body.FirstName); !ok {
				respond.Error(w, http.StatusUnprocessableEntity, "Enter a first name under 50 characters.")
				return
			}
			if legalLast, ok = auth.CleanName(*body.LastName); !ok {
				respond.Error(w, http.StatusUnprocessableEntity, "Enter a last name under 50 characters.")
				return
			}
		}
	}
	for _, v := range []*string{body.DemoURL, body.ScreenshotURL} {
		if v != nil && strings.TrimSpace(*v) == "" {
			respond.Error(w, http.StatusUnprocessableEntity, "Give a link: a shipped project needs a demo and a screenshot.")
			return
		}
	}
	if body.Category != nil && strings.TrimSpace(*body.Category) == "" {
		respond.Error(w, http.StatusUnprocessableEntity, "Pick a category: a shipped project needs one.")
		return
	}

	found, err := a.Queries.GetAnyProject(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That project doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if found.UserID == reviewer.ID {
		respond.Error(w, http.StatusForbidden, "You can't change your own project from here. Edit it on its page.")
		return
	}
	// Moving it to hardware: whether it's only CAD, asked before anything's
	// locked.
	var cad *bool
	if body.Hardware != nil && *body.Hardware && !projectkind.Of(found).Hardware() {
		cad = a.cadOnly(r.Context(), deref(found.RepoUrl), deref(cmpOr(body.DemoURL, found.DemoUrl)))
	}

	tx, err := a.Pool.Begin(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := a.Queries.WithTx(tx)
	if _, err := q.LockUser(r.Context(), found.UserID); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	project, err := q.LockProject(r.Context(), db.LockProjectParams{ID: id, UserID: found.UserID})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	submissions, err := q.ListSubmissions(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if len(submissions) == 0 {
		respond.Error(w, http.StatusConflict, "This project hasn't been shipped, so there's nothing to review.")
		return
	}
	before := project
	from := projectkind.Of(before)
	to, status, problem := (projectFields{DemoURL: body.DemoURL, ScreenshotURL: body.ScreenshotURL, Category: body.Category, Hardware: body.Hardware, byReviewer: true}).apply(&project, submissions)
	if problem != "" {
		respond.Error(w, status, problem)
		return
	}
	moved := to.Hardware() != from.Hardware()
	switch {
	case moved && projectkind.HardRejected(before, submissions):
		respond.Error(w, http.StatusConflict, "This project was rejected and can't be shipped again, so it stays "+from.Label()+".")
		return
	case moved && projectkind.TypeFixed(before, submissions):
		respond.Error(w, http.StatusConflict, "This project already has an approved ship as "+from.Label()+", so it stays "+from.Label()+".")
		return
	// The move cleared its category, and software can't ship without one.
	case moved && !to.Hardware() && project.Category == nil:
		respond.Error(w, http.StatusUnprocessableEntity, "Pick a category: a software project needs one to ship.")
		return
	}
	if moved && to.Hardware() && cad != nil {
		project.Category = hardwareCategory(*cad)
	}

	// What changed, in words the maker sees on their project.
	var changes []string
	if deref(before.DemoUrl) != deref(project.DemoUrl) {
		changes = append(changes, "the demo link to "+deref(project.DemoUrl)+" (it was "+orNone(before.DemoUrl)+")")
	}
	if deref(before.ScreenshotUrl) != deref(project.ScreenshotUrl) {
		changes = append(changes, "the screenshot")
	}
	// A move changes the category too, which isn't news.
	if !moved && deref(before.Category) != deref(project.Category) {
		change := "the category to " + categoryLabels[*project.Category]
		if before.Category != nil {
			change += " (it was " + categoryLabels[*before.Category] + ")"
		}
		changes = append(changes, change)
	}
	if nameChanged {
		var err error
		if body.ResetLegalName {
			_, err = q.ResetUserLegalName(r.Context(), found.UserID)
		} else {
			_, err = q.SetUserLegalName(r.Context(), db.SetUserLegalNameParams{ID: found.UserID, FirstName: legalFirst, LastName: legalLast})
		}
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	links, err := q.ListProjectHackatimeLinks(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if len(changes) > 0 || moved {
		if project, err = projectkind.Save(r.Context(), q, before, project, to, true); err != nil {
			respond.ServerError(w, r, err)
			return
		}
		kind, message := db.ShipEventKindComment, "A reviewer changed "+strings.Join(changes, " and ")+"."
		if moved {
			kind = db.ShipEventKindNote
			message = moveMessage(from, to, submissions, changes)
		}
		if _, err := q.AddShipEvent(r.Context(), db.AddShipEventParams{SubmissionID: submissions[0].ID, Kind: kind,
			ActorID: &reviewer.ID, Stage: submissions[0].Status, Message: &message}); err != nil {
			respond.ServerError(w, r, err)
			return
		}
		// A ship rejected before the move loses its time now, as one rejected
		// after it would. For a journal ship, moveMessage says so.
		if moved && submissions[0].Status == db.SubmissionStatusRejected && projectkind.OfShip(submissions[0]) != projectkind.JournalShip {
			if err := rejectedMovedShip(r.Context(), q, submissions[0], &reviewer.ID, ""); err != nil {
				respond.ServerError(w, r, err)
				return
			}
		}
	}
	// They can't finish it in a queue they don't review, so they don't hold
	// it there.
	if moved && !permissionsOf(reviewer).canDecide(submissions[0].Status, to.Hardware()) {
		if _, err := q.ReleaseClaim(r.Context(), db.ReleaseClaimParams{ID: submissions[0].ID, UserID: &reviewer.ID}); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toProjectJSON(project, links, submissions))
}

// categoryLabels are the categories as makers see them.
var categoryLabels = map[string]string{"website": "Website", "webapp": "Webapp", "game": "Game", "cli": "CLI", "api": "API", "other": "Other", cadCategory: "CAD"}

// moveMessage is what a reviewer moving a project from one kind to another
// tells its maker, with changes, what else they changed: written once, as it
// happens, and kept on the timeline as it was. submissions are the
// project's, newest first: one in review moves with it, keeping the time it
// claimed.
func moveMessage(from, to projectkind.Kind, submissions []db.Submission, changes []string) string {
	ship := submissions[0]
	what, after := "this project", ""
	switch {
	case inReview(ship.Status):
		what += " and this ship"
		after = " " + shipNumber(ship, submissions) + " is still reviewed on its time from " + shipSource(ship) + "."
	case to.KeepsJournal():
		after = " Your journal counts again."
	case to == projectkind.HardwareJournalMd:
		after = " Your JOURNAL.md counts again."
	case from.KeepsJournal():
		after = " Time from your journal doesn't count on a software project, so it can't be shipped."
	}
	message := "A reviewer moved " + what + " from " + from.Label() + " to " + to.Label()
	if len(changes) > 0 {
		message += " and changed " + strings.Join(changes, " and ")
	}
	return message + "." + after
}

// countsAgain says links count again, with the seconds on them no ship
// claimed.
func countsAgain(links []string, seconds int) string {
	counts, its := "counts", "its"
	if len(links) > 1 {
		counts, its = "count", "their"
	}
	if seconds == 0 {
		return joinList(links) + " " + counts + " again."
	}
	return joinList(links) + " " + counts + " again: " + its + " " + hoursText(seconds) + " that no ship claims can be shipped."
}

// unclaimedHackatime is the time on project's Hackatime projects, links,
// that no ship claimed, as its page shows it: 0 if Hackatime can't say.
func (a *API) unclaimedHackatime(r *http.Request, owner *db.User, project db.Project, links []string, submissions []db.Submission) (int, error) {
	userLinks, err := a.Queries.ListHackatimeLinks(r.Context(), owner.ID)
	if err != nil {
		return 0, err
	}
	claimed, err := a.Queries.ClaimedSecondsForUser(r.Context(), owner.ID)
	if err != nil {
		return 0, err
	}
	totals, problem, err := a.hackatimeTotals(r, owner, project, links, userLinks)
	if err != nil || problem != "" {
		return 0, err
	}
	accounted, _ := accountedFor(submissions)
	return totals.unclaimed(accounted, int(claimed)), nil
}

// rejectedMovedShip tells s's maker, on its timeline, when s is rejected as
// a kind its project isn't anymore (a reviewer moved the project while it
// waited): what it claimed can't be shipped again. Written once, as it's
// rejected, by actor, who rejected it or let the rejection take effect (nil:
// Robert did), with internal for reviewers only.
func rejectedMovedShip(ctx context.Context, q *db.Queries, s db.Submission, actor *int64, internal string) error {
	project, err := q.GetAnyProject(ctx, s.ProjectID)
	if err != nil {
		return err
	}
	submissions, err := q.ListSubmissions(ctx, s.ProjectID)
	if err != nil {
		return err
	}
	kind, hard := projectkind.Of(project), projectkind.HardRejected(project, submissions)
	message := shipNumber(s, submissions) + " was rejected"
	switch {
	case kind.Makes(projectkind.OfShip(s)):
		return nil
	case kind == projectkind.Software: // a journal ship
		message += ", and its " + shipTime(s) + " can't be shipped now that this is a software project."
	// The rest are Hackatime ships of a hardware project. A hard-rejected one
	// can't ship anything, so there's nowhere to write it up.
	case hard:
		message += ", so its " + shipTime(s) + " can't be shipped now."
	// Its maker hasn't picked how the project tracks its time, or can still
	// change it: Lapse / Hackatime would count its time again, and anything
	// else wouldn't.
	case kind == projectkind.HardwareUnchosen || projectkind.ModeFixed(project) == "":
		message += ". Its " + shipTime(s) + " can only be shipped again if you pick Lapse / Hackatime for this project on the project page. Otherwise, write that work up in your journal or JOURNAL.md."
	default:
		journal := "journal"
		if kind == projectkind.HardwareJournalMd {
			journal = "JOURNAL.md"
		}
		message += ", so its " + shipTime(s) + " can't be shipped now. Write that work up in your " + journal + " instead."
	}
	_, err = q.AddShipEvent(ctx, db.AddShipEventParams{SubmissionID: s.ID, Kind: db.ShipEventKindNote,
		ActorID: actor, Robert: actor == nil, Stage: db.SubmissionStatusRejected, Message: &message, Internal: nonEmpty(internal)})
	return err
}

// shipTime is the time ship s claimed and where from, to its maker.
func shipTime(s db.Submission) string {
	if projectkind.OfShip(s) == projectkind.JournalMdShip { // its reviewer sets them
		return "hours from " + shipSource(s)
	}
	return hoursText(int(s.NewSeconds)) + " from " + shipSource(s)
}

// shipSource is where the time ship s claimed is from, to its maker.
func shipSource(s db.Submission) string {
	switch projectkind.OfShip(s) {
	case projectkind.JournalMdShip:
		return "your JOURNAL.md"
	case projectkind.JournalShip:
		return "your journal"
	default:
		return "Hackatime (" + joinList(s.HackatimeProjects) + ")"
	}
}

// shipNumber is "Ship #N", s's number on its project (the first is #1), as
// its maker sees it; submissions are the project's, newest first.
func shipNumber(s db.Submission, submissions []db.Submission) string {
	i := slices.IndexFunc(submissions, func(t db.Submission) bool { return t.ID == s.ID })
	return "Ship #" + strconv.Itoa(len(submissions)-i)
}

func orNone(s *string) string {
	if s == nil || *s == "" {
		return "empty"
	}
	return *s
}
