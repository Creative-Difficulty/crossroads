package api

// Reviewers fixing a project's demo link, screenshot and category, or moving
// it between the software and hardware queues, so a ship that only needs a
// better link doesn't have to be rejected and shipped again, and the review
// queues and their filters stay right.

import (
	"context"
	"errors"
	"fmt"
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
// of it has been approved, or it was hard-rejected, it can't be moved and its
// category can't change (projectkind.TypeFixed). A move takes the whole
// project and its ship waiting for review (INTERNALS.md, "Project kinds").
// Each change goes on the timeline of the project's latest ship as a comment
// the maker sees, saying what it was before, and for a move what it means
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
	owner, err := q.LockUser(r.Context(), found.UserID)
	if err != nil {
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
	switch {
	case moved:
		// Its category went with the move, so only one given with it is news.
		if project.Category != nil && !to.Hardware() {
			changes = append(changes, "the category to "+categoryLabels[*project.Category])
		}
	case deref(before.Category) != deref(project.Category):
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
			if message, err = a.moveMessage(r, q, &owner, project, from, to, submissions, links, changes); err != nil {
				respond.ServerError(w, r, err)
				return
			}
		}
		if _, err := q.AddShipEvent(r.Context(), db.AddShipEventParams{SubmissionID: submissions[0].ID, Kind: kind,
			ActorID: &reviewer.ID, Stage: submissions[0].Status, Message: &message}); err != nil {
			respond.ServerError(w, r, err)
			return
		}
		// A ship rejected before the move loses its time now, as one rejected
		// after it would. A rejected journal ship's entries are free again, so
		// moveMessage has already said what happens to their time.
		if moved && submissions[0].Status == db.SubmissionStatusRejected && projectkind.OfShip(submissions[0]) != projectkind.JournalShip {
			if err := rejectedMovedShip(r.Context(), q, submissions[0], &reviewer.ID); err != nil {
				respond.ServerError(w, r, err)
				return
			}
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toProjectJSON(project, links, submissions))
}

// moveMessage is what a reviewer moving project from one kind to another
// tells its maker, with changes, what else they changed: written once, as it
// happens, and kept on the timeline as it was, since the project changes
// after. So for a project whose maker hasn't picked how it tracks its time,
// it promises nothing that their pick could change. Time that counts again,
// or stops counting, is said with its hours as they are then.
func (a *API) moveMessage(r *http.Request, q *db.Queries, owner *db.User, project db.Project, from, to projectkind.Kind, submissions []db.Submission, links, changes []string) (string, error) {
	lines := []string{"A reviewer moved this project to " + to.Label() + " (it was " + from.Label() + ")"}
	if len(changes) > 0 {
		lines[0] += " and changed " + strings.Join(changes, " and ")
	}
	lines[0] += "."
	// The ship waiting for review moved with it, keeping what it claimed.
	waiting := submissions[0]
	ship := shipNumber(waiting, submissions)
	took := inReview(waiting.Status) && !to.Makes(projectkind.OfShip(waiting))
	switch {
	case took && to == projectkind.HardwareUnchosen:
		lines = append(lines, ship+" moved to the hardware queue with it and is still reviewed on its "+shipTime(waiting)+".")
	case took && to.Hardware(): // a ship from when it was software
		lines = append(lines, ship+" still counts its "+shipTime(waiting)+", but only that ship. "+noHackatimeAfter)
	case took: // a journal ship
		lines = append(lines, ship+" moved to the software queue with it and is still reviewed on its "+
			strings.TrimPrefix(shipTime(waiting), "hours from your ")+", but only that ship: ships after it count time from Hackatime.")
	}
	// Its links are locked while its time doesn't come from Hackatime. One
	// whose maker hasn't picked how it tracks its time isn't told they are:
	// picking Lapse / Hackatime counts them again.
	if len(links) > 0 && from.Hackatime() != to.Hackatime() && to != projectkind.HardwareUnchosen {
		stays, it := "stays", "it"
		if len(links) > 1 {
			stays, it = "stay", "them"
		}
		if to.Hardware() {
			line := fmt.Sprintf("%s %s locked to this project, so no other project can use %s.", joinList(links), stays, it)
			if !took {
				line += " Hackatime doesn't count on this hardware project."
			}
			lines = append(lines, line)
		} else {
			seconds, err := a.unclaimedHackatime(r, owner, project, links, submissions)
			if err != nil {
				return "", err
			}
			lines = append(lines, countsAgain(links, seconds))
		}
	}
	if to == projectkind.HardwareUnchosen {
		lines = append(lines, "Pick how this project tracks its time on the project page before you ship it again.")
	}
	// Its journal on Crossroads stops counting on software, and counts again
	// when it's back.
	entries, err := q.ListJournalEntries(r.Context(), project.ID)
	if err != nil {
		return "", err
	}
	switch unclaimed := unclaimedSeconds(entries); {
	case len(entries) == 0:
	case unclaimed > 0 && to.KeepsJournal():
		lines = append(lines, "Your journal counts again: its "+hoursText(unclaimed)+" that no ship claimed can be shipped.")
	case to.KeepsJournal():
		lines = append(lines, "Your journal counts again.")
	case unclaimed > 0:
		lines = append(lines, "Your "+hoursText(unclaimed)+" in journal entries no ship claimed won't count now that this is a software project.")
	default:
		lines = append(lines, "Your journal stays on the project, read-only.")
	}
	if to == projectkind.HardwareJournalMd && !took {
		lines = append(lines, "Your JOURNAL.md counts again.")
	}
	return strings.Join(lines, " "), nil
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
	return joinList(links) + " " + counts + " again: " + its + " " + hoursText(seconds) + " that no ship claimed can be shipped."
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
// waited): what it claimed can't be shipped again. A rejected JOURNAL.md
// ship with Hackatime time carried over says that time still counts. Written once, as it's
// rejected, by actor, who rejected it or let the rejection take effect; nil is Robert.
func rejectedMovedShip(ctx context.Context, q *db.Queries, s db.Submission, actor *int64) error {
	project, err := q.GetAnyProject(ctx, s.ProjectID)
	if err != nil {
		return err
	}
	submissions, err := q.ListSubmissions(ctx, s.ProjectID)
	if err != nil {
		return err
	}
	links, err := q.ListProjectHackatimeLinks(ctx, project.ID)
	if err != nil {
		return err
	}
	kind, hard := projectkind.Of(project), projectkind.HardRejected(project, submissions)
	// Its Hackatime time from before journals counts once more, on the next ship.
	legacy := !hard && projectkind.LegacyHackatime(project, len(links) > 0, submissions)
	message := shipNumber(s, submissions) + " was rejected"
	switch {
	case kind.Makes(projectkind.OfShip(s)):
		if !legacy || s.LegacyHackatimeSeconds == nil || *s.LegacyHackatimeSeconds == 0 {
			return nil
		}
		message += ". Its " + hoursText(int(*s.LegacyHackatimeSeconds)) + " carried over from Hackatime still counts once, on your next ship."
	case kind == projectkind.Software: // a journal ship
		message += ", and its " + shipTime(s) + " can't be shipped now that this is a software project."
	// The rest are Hackatime ships of a hardware project. A hard-rejected one
	// can't ship anything, so there's nowhere to write it up.
	case hard:
		message += ", so its " + shipTime(s) + " can't be shipped now."
	// Its maker hasn't picked how the project tracks its time, or can still
	// change it: Lapse / Hackatime would count its time again, and anything
	// else wouldn't.
	case kind == projectkind.HardwareUnchosen && legacy:
		message += ". Its " + shipTime(s) + " can be shipped again: pick how this project tracks its time on the project page first. Lapse / Hackatime keeps counting it, and with a JOURNAL.md it counts once, on your next ship. With your journal on Crossroads it doesn't count, so write that work up there instead."
	case kind == projectkind.HardwareUnchosen || projectkind.ModeFixed(project) == "":
		message += ". Its " + shipTime(s) + " can only be shipped again if you pick Lapse / Hackatime for this project on the project page. Otherwise, write that work up in your journal or JOURNAL.md."
	case legacy:
		message += ". Its " + shipTime(s) + " is from before journals, so it counts once, on your next ship, with your JOURNAL.md. " + noHackatimeAfter
	default:
		journal := "journal"
		if kind == projectkind.HardwareJournalMd {
			journal = "JOURNAL.md"
		}
		message += ", so its " + shipTime(s) + " can't be shipped now. Write that work up in your " + journal + " instead."
	}
	_, err = q.AddShipEvent(ctx, db.AddShipEventParams{SubmissionID: s.ID, Kind: db.ShipEventKindNote,
		ActorID: actor, Robert: actor == nil, Stage: db.SubmissionStatusRejected, Message: &message})
	return err
}

// noHackatimeAfter ends every message about Hackatime time on a hardware
// project: whatever counted, counted on one ship.
const noHackatimeAfter = "After it, Hackatime doesn't count on this hardware project."

// shipTime is the time ship s claimed and where from, to its maker.
func shipTime(s db.Submission) string {
	switch projectkind.OfShip(s) {
	case projectkind.JournalMdShip:
		return "hours from your JOURNAL.md"
	case projectkind.JournalShip:
		return hoursText(int(s.NewSeconds)) + " from your journal"
	default:
		return hoursText(int(s.NewSeconds)) + " from Hackatime (" + joinList(s.HackatimeProjects) + ")"
	}
}

// shipNumber is "Ship #N", s's number on its project (the first is #1), as
// its maker sees it; submissions are the project's, newest first.
func shipNumber(s db.Submission, submissions []db.Submission) string {
	i := slices.IndexFunc(submissions, func(t db.Submission) bool { return t.ID == s.ID })
	return "Ship #" + strconv.Itoa(len(submissions)-i)
}

// categoryLabels are the categories as makers see them.
var categoryLabels = map[string]string{"website": "Website", "webapp": "Webapp", "game": "Game", "cli": "CLI", "api": "API", "other": "Other", cadCategory: "CAD"}

func orNone(s *string) string {
	if s == nil || *s == "" {
		return "empty"
	}
	return *s
}
