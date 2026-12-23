package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/hackatime"
	"github.com/scherepi/crossroads-backend/projectkind"
	"github.com/scherepi/crossroads-backend/respond"
)

type projectJSON struct {
	ID                int64    `json:"id"`
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	RepoURL           *string  `json:"repo_url"`
	DemoURL           *string  `json:"demo_url"`
	ScreenshotURL     *string  `json:"screenshot_url"`
	Category          *string  `json:"category"`      // see projectCategories; null until its maker picks one
	RepoLanguage      *string  `json:"repo_language"` // what GitHub said when it last shipped, or null
	Hardware          bool     `json:"hardware"`      // reviewed in the hardware queue; its category is "cad" if it's only CAD, or else null
	HackatimeProjects []string `json:"hackatime_projects"`
	ApprovedSeconds   int      `json:"approved_seconds"`
	// Hackatime projects still linked to it that don't count, since its time
	// comes from elsewhere: picking Lapse / Hackatime counts them again.
	LockedHackatimeProjects []string `json:"locked_hackatime_projects,omitempty"`

	JournalMd         bool       `json:"journal_md"`            // hardware in JOURNAL.md mode
	JournalMode       *string    `json:"journal_mode"`          // "crossroads", "journal_md" or "hackatime" (Lapse / Hackatime); null until chosen
	TypeFixed         bool       `json:"type_fixed"`            // its type and category can't change (projectkind.TypeFixed)
	MovedByReviewerAt *time.Time `json:"moved_by_reviewer_at"`  // when a reviewer last moved it between software and hardware
	KindLocked        string     `json:"kind_locked,omitempty"` // only on GET /projects/{id}: projectkind.MakerLocked
	// Only on GET /projects/{id}: projectkind.ModeFixed, why its journal mode
	// can't change anymore.
	JournalModeFixed string `json:"journal_mode_fixed,omitempty"`
	// A hard reject stopped it being shipped again, until HQ or an admin
	// allows it.
	ResubmitBlocked bool      `json:"resubmit_blocked"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	// Only on GET /projects/{id}: UnsubmittedSeconds is the time shipping now
	// would claim, fresh from Hackatime or from its journal entries. If
	// Hackatime couldn't be asked, HackatimeError says why instead.
	HackatimeSeconds   *int `json:"hackatime_seconds,omitempty"`
	UnsubmittedSeconds *int `json:"unsubmitted_seconds,omitempty"`
	// The most its owner has unsubmitted across all their projects together
	// (the person's limit), which adding up every project's
	// UnsubmittedSeconds can go over: time that counted toward two projects
	// at once is unsubmitted on both.
	OwnerUnsubmittedSeconds *int   `json:"owner_unsubmitted_seconds,omitempty"`
	HackatimeError          string `json:"hackatime_error,omitempty"`
	// The least new time shipping it now needs: minShipSeconds, or 0 after a
	// soft reject. Only on GET /projects/{id}, with UnsubmittedSeconds.
	MinShipSeconds *int `json:"min_ship_seconds,omitempty"`
	// Only on GET /projects/{id}: the entries written on Crossroads.
	Journal []journalEntryJSON `json:"journal,omitempty"`
	// When journals went live, for a project whose Hackatime time from before
	// then still counts once, on its next JOURNAL.md ship
	// (projectkind.LegacyHackatime, with none in review); and, only on GET /projects/{id}, how
	// much that is, unless Hackatime couldn't say.
	LegacyHackatimeCutoff  *time.Time `json:"legacy_hackatime_cutoff,omitempty"`
	LegacyHackatimeSeconds *int       `json:"legacy_hackatime_seconds,omitempty"`

	Submissions []submissionJSON `json:"submissions"` // newest first

	// Only on GET /projects/{id}: special stamps stuck on it. Nothing
	// private, so it can be shown to anyone viewing the project.
	Stamps []placedStampJSON `json:"stamps,omitempty"`
}

type submissionJSON struct {
	ID int64 `json:"id"`
	// For participants: pending, final_check (a reviewer approved it, and it's
	// waiting for the fraud check or HQ), approved or rejected. Reviewers see
	// the real stage (see db.SubmissionStatus).
	Status            string   `json:"status"`
	HackatimeProjects []string `json:"hackatime_projects"`
	HackatimeSeconds  int32    `json:"hackatime_seconds"`
	NewSeconds        int32    `json:"new_seconds"`
	ApprovedSeconds   *int32   `json:"approved_seconds"`
	Feedback          *string  `json:"feedback"`
	NotesForReviewers *string  `json:"notes_for_reviewers"` // what the maker wrote when shipping
	// A re-ship's: what changed since the project was last approved.
	Changes     *string   `json:"changes"`
	SubmittedAt time.Time `json:"submitted_at"`
	// When its time was last counted: when it was shipped, or later if its
	// maker added the time tracked since, while it waited for review.
	CountedAt  time.Time  `json:"counted_at"`
	ReviewedAt *time.Time `json:"reviewed_at"`
	// It claimed journal time, not Hackatime's; from a JOURNAL.md (claiming
	// none) if journal_md. Fixed when it was made.
	Journal   bool `json:"journal"`
	JournalMd bool `json:"journal_md"`
	// A JOURNAL.md ship of a project that tracked on Hackatime before
	// journals: the Hackatime time no earlier ship claimed, when it was made,
	// which its reviewer counts too. Null on any other ship.
	LegacyHackatimeSeconds *int32 `json:"legacy_hackatime_seconds"`

	// Only on GET /projects/{id}: what reviewers have said to them about
	// this ship, oldest first.
	Messages []messageJSON `json:"messages,omitempty"`

	// Only filled in for reviewers.
	InternalNotes   *string         `json:"internal_notes,omitempty"`
	ReviewerID      *int64          `json:"reviewer_id,omitempty"`
	Checks          json.RawMessage `json:"checks,omitempty"` // the automatic checks when the reviewer decided
	FraudReasons    []string        `json:"fraud_reasons,omitempty"`
	FraudReviewerID *int64          `json:"fraud_reviewer_id,omitempty"`
	FraudReviewedAt *time.Time      `json:"fraud_reviewed_at,omitempty"`
	HQReviewerID    *int64          `json:"hq_reviewer_id,omitempty"`
	HQReviewedAt    *time.Time      `json:"hq_reviewed_at,omitempty"`
	// Why it's approved for more than Hackatime tracked.
	OverrideReason *string `json:"override_reason,omitempty"`
	// What the first reviewer said accounts for the hours.
	TechnicalFeatures *string `json:"technical_features,omitempty"`
	// The reviewer the fraud check or HQ sent it back to, to change their
	// review (the latest sent_back event says why).
	ReturnedTo *int64 `json:"returned_to,omitempty"`
}

// messageJSON is something a reviewer said to the participant.
type messageJSON struct {
	Kind      string    `json:"kind"` // comment, approval, final_check, rejection
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

// participantKind is what a participant is told about where a message came
// from. The fraud check and HQ sign-off are both "the final check" to them,
// like participantStatus below: the event kind alone must not say which.
func participantKind(kind db.ShipEventKind) string {
	switch kind {
	case db.ShipEventKindFraudPass, db.ShipEventKindFinalApproval:
		return "final_check"
	}
	return string(kind)
}

// participantStatus is how a participant sees a ship's stage. They aren't
// told whether it's at the fraud check or waiting for HQ, or that a hard
// reject of it is waiting to be checked.
func participantStatus(status db.SubmissionStatus) string {
	if status == db.SubmissionStatusFraudCheck || status == db.SubmissionStatusAwaitingHq || status == db.SubmissionStatusRejectCheck {
		return "final_check"
	}
	return string(status)
}

func toProjectJSON(project db.Project, links []string, submissions []db.Submission) projectJSON {
	kind := projectkind.Of(project)
	p := projectJSON{
		ID:                project.ID,
		Name:              project.Name,
		Description:       project.Description,
		RepoURL:           project.RepoUrl,
		DemoURL:           project.DemoUrl,
		ScreenshotURL:     project.ScreenshotUrl,
		Category:          project.Category,
		RepoLanguage:      nonEmpty(deref(project.RepoLanguage)),
		Hardware:          kind.Hardware(),
		JournalMd:         kind == projectkind.HardwareJournalMd,
		JournalMode:       project.JournalMode,
		TypeFixed:         projectkind.TypeFixed(project, submissions),
		MovedByReviewerAt: project.MovedByReviewerAt,
		HackatimeProjects: links,
		CreatedAt:         project.CreatedAt,
		UpdatedAt:         project.UpdatedAt,
		ResubmitBlocked:   project.ResubmitBlockedAt != nil,
		Submissions:       []submissionJSON{},
	}
	// Links on a project whose time doesn't come from Hackatime (from before
	// journals, or from before a reviewer moved it) stay but count for
	// nothing, so they're listed apart.
	if !kind.Hackatime() {
		p.LockedHackatimeProjects = links
	}
	if p.HackatimeProjects == nil || !kind.Hackatime() {
		p.HackatimeProjects = []string{}
	}
	for _, s := range submissions {
		if s.Status == db.SubmissionStatusApproved {
			p.ApprovedSeconds += int(*s.ApprovedSeconds)
		}
		p.Submissions = append(p.Submissions, toSubmissionJSON(s))
	}
	if projectkind.LegacyHackatime(project, len(links) > 0, submissions) && project.ResubmitBlockedAt == nil &&
		!slices.ContainsFunc(submissions, func(s db.Submission) bool { return inReview(s.Status) && s.JournalCommit != nil }) {
		p.LegacyHackatimeCutoff = project.JournalsLiveAt
	}
	return p
}

func toSubmissionJSON(s db.Submission) submissionJSON {
	// A hard reject waiting for its check looks like the stage it was
	// rejected at: the final check if it had been approved (it kept its
	// hours), review if not. Its own feedback isn't on the ship until then.
	if s.Status == db.SubmissionStatusRejectCheck && s.ApprovedSeconds == nil {
		s.Status, s.ReviewedAt = db.SubmissionStatusPending, nil
	}
	return submissionJSON{
		ID:                     s.ID,
		Status:                 participantStatus(s.Status),
		Journal:                projectkind.OfShip(s) != projectkind.HackatimeShip,
		JournalMd:              projectkind.OfShip(s) == projectkind.JournalMdShip,
		LegacyHackatimeSeconds: s.LegacyHackatimeSeconds,
		HackatimeProjects:      s.HackatimeProjects,
		HackatimeSeconds:       s.HackatimeSeconds,
		NewSeconds:             s.NewSeconds,
		ApprovedSeconds:        s.ApprovedSeconds,
		Feedback:               s.Feedback,
		NotesForReviewers:      s.NotesForReviewers,
		Changes:                s.Changes,
		SubmittedAt:            s.SubmittedAt,
		CountedAt:              s.CountedAt,
		ReviewedAt:             s.ReviewedAt,
	}
}

// accountedFor looks at a project's submissions and returns how much of its
// Hackatime time its approved submissions and its ship in review have
// covered, including time a reviewer didn't accept, and every Hackatime
// project paid out on it. Ships that claimed journal time (a hardware
// project's) didn't claim any of its Hackatime time, but for a JOURNAL.md
// ship's from before journals (legacy_hackatime_seconds).
func accountedFor(submissions []db.Submission) (seconds int, paid map[string]bool) {
	paid = map[string]bool{}
	for _, s := range submissions {
		if s.Status == db.SubmissionStatusRejected {
			continue
		}
		if !s.Journal {
			seconds += int(s.NewSeconds)
		} else if s.LegacyHackatimeSeconds != nil {
			seconds += int(*s.LegacyHackatimeSeconds)
		} else {
			continue
		}
		if s.Status != db.SubmissionStatusApproved {
			continue
		}
		for _, name := range s.HackatimeProjects {
			paid[name] = true
		}
	}
	return seconds, paid
}

// hackatimeTotals is what Hackatime says about a project and its owner.
type hackatimeTotals struct {
	Project int // on the project's Hackatime projects
	// On every Hackatime project its owner has linked to any of their
	// projects, with time that counted toward several counted once.
	User      int
	Convicted bool
}

// unclaimed is how much of a project's time can still be submitted: what's
// been added since its approved submissions and its ship in review, but never
// more than its owner has left unclaimed across all their projects. The second
// limit is what stops time that counted toward two projects at once, or that
// moved to a renamed Hackatime project, from being paid twice.
func (t hackatimeTotals) unclaimed(projectAccountedFor, userClaimed int) int {
	return max(0, min(t.Project-projectAccountedFor, t.User-userClaimed))
}

// hasPending says whether a project has a ship in review, at any stage.
// sameNames says whether a and b hold the same names, in any order.
func sameNames(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

// minShipSeconds is the least new time a ship can claim: an hour.
const minShipSeconds = 3600

// shipMinimum is the least new time shipping a project now needs, given its
// submissions (newest first). A first ship and a ship after an approval need
// minShipSeconds; shipping again after a soft reject doesn't, since it's the
// same work, fixed up. (A hard reject stops it being shipped at all.)
func shipMinimum(submissions []db.Submission) int {
	if len(submissions) > 0 && submissions[0].Status == db.SubmissionStatusRejected {
		return 0
	}
	return minShipSeconds
}

// shortHours is time for people, in minutes under an hour: "40m", "1h", "2.5h".
func shortHours(seconds int) string {
	if seconds < 3600 {
		return fmt.Sprintf("%dm", seconds/60)
	}
	return hoursText(seconds)
}

func hasPending(submissions []db.Submission) bool {
	return slices.ContainsFunc(submissions, func(s db.Submission) bool {
		return inReview(s.Status)
	})
}

// noHackatimeHere is the answer to linking Hackatime projects to a project
// whose time doesn't come from Hackatime.
const noHackatimeHere = "This project doesn't track its time with Hackatime, so no Hackatime projects can be linked to it."

// pickModeFirst is the answer to shipping a hardware project whose maker
// hasn't picked how it tracks its time: one from before journals, or one a
// reviewer moved to hardware.
const pickModeFirst = "Pick how this project tracks its time first."

// noHackatimeYet is the answer to linking Hackatime projects to one of those.
const noHackatimeYet = "Pick how this project tracks its time first: Hackatime projects can only be linked in Lapse / Hackatime mode."

// hardRejectedProblem is the answer to changing a hard-rejected project in any
// way: its details, its journal, the pictures in it, or shipping it. It stays
// as reviewers saw it (and keeps its Hackatime projects, so their time can't
// be shipped again elsewhere) until HQ or an admin undoes the hard reject.
const hardRejectedProblem = "This project was rejected and can't be shipped again, so it can't be changed. If you think that's a mistake, ask an organizer."

// projectCategories are what sort of software project it can be, as the API
// names them, in the order they're shown.
var projectCategories = []string{"website", "webapp", "game", "cli", "api", "other"}

// projectFields is the body of POST and PATCH /projects. Fields left out
// aren't changed. A URL or the category set to "" is cleared.
// hackatime_projects replaces the whole list. hardware and journal_mode
// switch its kind (backend/projectkind).
type projectFields struct {
	Name              *string  `json:"name"`
	Description       *string  `json:"description"`
	RepoURL           *string  `json:"repo_url"`
	DemoURL           *string  `json:"demo_url"`
	ScreenshotURL     *string  `json:"screenshot_url"`
	Category          *string  `json:"category"`
	Hardware          *bool    `json:"hardware"`
	HackatimeProjects []string `json:"hackatime_projects"`
	JournalMode       *string  `json:"journal_mode"`
	byReviewer        bool     // a reviewer is moving it (projectkind.Want)
}

// apply copies the fields that were sent onto project, except its kind, and
// returns the kind they ask for. submissions are the project's, for whether
// its category is fixed. If the result isn't valid, it returns a status and a
// problem to show the person.
func (f projectFields) apply(project *db.Project, submissions []db.Submission) (projectkind.Kind, int, string) {
	to, status, problem := projectkind.Want(*project, f.Hardware, f.JournalMode, f.byReviewer)
	if problem != "" {
		return to, status, problem
	}
	if f.Name != nil {
		project.Name = strings.TrimSpace(*f.Name)
	}
	if f.Description != nil {
		project.Description = strings.TrimSpace(*f.Description)
	}
	for _, link := range []struct {
		label string
		value *string
		field **string
	}{
		{"The repo link", f.RepoURL, &project.RepoUrl},
		{"The demo link", f.DemoURL, &project.DemoUrl},
		{"The screenshot link", f.ScreenshotURL, &project.ScreenshotUrl},
	} {
		if link.value == nil {
			continue
		}
		value := strings.TrimSpace(*link.value)
		if value == "" {
			*link.field = nil
			continue
		}
		if !isWebURL(value) {
			return to, http.StatusUnprocessableEntity, link.label + " has to start with http:// or https://."
		}
		*link.field = &value
	}
	before := project.Category
	typeChanges := to.Hardware() != projectkind.Of(*project).Hardware()
	if typeChanges {
		project.Category = nil
	}
	if f.Category != nil {
		switch category := strings.TrimSpace(*f.Category); {
		case category == "":
			project.Category = nil
		case to.Hardware():
			return to, http.StatusUnprocessableEntity, "Hardware projects don't have a category."
		case !slices.Contains(projectCategories, category):
			return to, http.StatusUnprocessableEntity, "Pick one of the categories: " + strings.Join(projectCategories, ", ") + "."
		default:
			project.Category = &category
		}
	}
	switch {
	// A type change is refused by the caller, with its own reason.
	case !typeChanges && deref(before) != deref(project.Category) && projectkind.HardRejected(*project, submissions):
		return to, http.StatusUnprocessableEntity, "This project was rejected and can't be shipped again, so its category can't change anymore."
	case !typeChanges && before != nil && *before != deref(project.Category) && projectkind.TypeFixed(*project, submissions):
		return to, http.StatusUnprocessableEntity, "This project already has an approved ship, so its category can't change anymore."
	case project.Name == "":
		return to, http.StatusUnprocessableEntity, "Give the project a name."
	case len(project.Name) > 100:
		return to, http.StatusUnprocessableEntity, "Keep the name under 100 characters."
	case len(project.Description) > 5000:
		return to, http.StatusUnprocessableEntity, "Keep the description under 5,000 characters."
	}
	return to, 0, ""
}

func isWebURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && len(s) <= 2048
}

// cleanHackatimeProjects trims, dedupes and sorts names, and returns a problem
// to show the person if any won't work.
func cleanHackatimeProjects(names []string) ([]string, string) {
	var clean []string
	for _, name := range names {
		name = strings.TrimSpace(name)
		switch {
		case name == "" || slices.Contains(clean, name):
			continue
		case strings.Contains(name, ","):
			return nil, "Hackatime project names can't contain commas."
		case len(name) > 200:
			return nil, "That Hackatime project name is too long."
		}
		clean = append(clean, name)
	}
	if len(clean) > 20 {
		return nil, "Link at most 20 Hackatime projects."
	}
	slices.Sort(clean)
	return clean, ""
}

// setHackatimeLinks makes project's linked Hackatime projects exactly want. It
// returns a problem to show the person if a link can't be added or removed.
func setHackatimeLinks(ctx context.Context, q *db.Queries, project db.Project, want []string, paid map[string]bool) (string, error) {
	mine, err := q.ListHackatimeLinks(ctx, project.UserID)
	if err != nil {
		return "", err
	}
	have := projectLinks(mine, project.ID)
	for _, name := range have {
		if slices.Contains(want, name) {
			continue
		}
		if paid[name] {
			return fmt.Sprintf("%s has already been paid out on this project, so it can't be unlinked.", name), nil
		}
		if err := q.UnlinkHackatimeProject(ctx, db.UnlinkHackatimeProjectParams{UserID: project.UserID, HackatimeProject: name}); err != nil {
			return "", err
		}
	}
	for _, name := range want {
		if slices.Contains(have, name) {
			continue
		}
		// Linked to another project already: say if it's locked there, where
		// it counts for nothing.
		if i := slices.IndexFunc(mine, func(l db.ProjectHackatimeProject) bool { return l.HackatimeProject == name }); i >= 0 {
			other, err := q.GetAnyProject(ctx, mine[i].ProjectID)
			if err != nil {
				return "", err
			}
			if !projectkind.Of(other).Hackatime() {
				return name + " is locked to another of your projects.", nil
			}
			return fmt.Sprintf("%s already counts toward another of your projects.", name), nil
		}
		if err := q.LinkHackatimeProject(ctx, db.LinkHackatimeProjectParams{UserID: project.UserID, HackatimeProject: name, ProjectID: project.ID}); err != nil {
			return "", err
		}
	}
	return "", nil
}

func (a *API) listProjects(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	projects, err := a.Queries.ListProjects(r.Context(), user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	links, err := a.Queries.ListHackatimeLinks(r.Context(), user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	submissions, err := a.Queries.ListSubmissionsForUser(r.Context(), user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}

	linksByProject := map[int64][]string{}
	for _, link := range links {
		linksByProject[link.ProjectID] = append(linksByProject[link.ProjectID], link.HackatimeProject)
	}
	submissionsByProject := map[int64][]db.Submission{}
	for _, s := range submissions {
		submissionsByProject[s.ProjectID] = append(submissionsByProject[s.ProjectID], s)
	}
	out := []projectJSON{}
	for _, project := range projects {
		out = append(out, toProjectJSON(project, linksByProject[project.ID], submissionsByProject[project.ID]))
	}
	respond.JSON(w, http.StatusOK, out)
}

func (a *API) getProject(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	id, ok := idParam(w, r, "projectID")
	if !ok {
		return
	}
	project, err := a.Queries.GetProject(r.Context(), db.GetProjectParams{ID: id, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That project doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	links, err := a.Queries.ListProjectHackatimeLinks(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	submissions, err := a.Queries.ListSubmissions(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	out := toProjectJSON(project, links, submissions)
	if out.Stamps, err = a.projectStamps(r, a.Queries, project.ID); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	events, err := a.Queries.ListProjectShipEvents(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	for i, sub := range out.Submissions {
		for _, e := range events {
			// Not a hard reject they haven't been told about.
			if e.ShipEvent.SubmissionID == sub.ID && e.ShipEvent.Message != nil && !e.HeldFromOwner {
				out.Submissions[i].Messages = append(out.Submissions[i].Messages, messageJSON{
					Kind: participantKind(e.ShipEvent.Kind), Message: *e.ShipEvent.Message, CreatedAt: e.ShipEvent.CreatedAt,
				})
			}
		}
	}

	// Journal entries are kept whatever its kind, read-only on any kind but
	// a hardware project with its journal on Crossroads (projectkind).
	kind := projectkind.Of(project)
	rows, err := a.Queries.ListJournalEntries(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	out.Journal = []journalEntryJSON{}
	for _, row := range rows {
		out.Journal = append(out.Journal, toJournalEntryJSON(row.JournalEntry, row.Claimed))
	}
	out.KindLocked = projectkind.MakerLocked(project, submissions, len(links) > 0, len(rows) > 0)
	out.JournalModeFixed = projectkind.ModeFixed(project)
	if kind.KeepsJournal() {
		unshipped := unclaimedSeconds(rows)
		// A hard reject means none of it can be shipped.
		if project.ResubmitBlockedAt != nil {
			unshipped = 0
		}
		out.UnsubmittedSeconds, out.MinShipSeconds = &unshipped, new(shipMinimum(submissions))
	}
	if out.LegacyHackatimeCutoff != nil {
		before, problem := a.hackatimeBeforeJournals(r, user, project, links)
		accounted, _ := accountedFor(submissions)
		if problem != "" { // shipping asks Hackatime, so it says why it can't
			out.HackatimeError = problem
		} else {
			out.LegacyHackatimeSeconds = new(max(0, before-accounted))
		}
	} else if kind.Hackatime() && len(links) > 0 {
		userLinks, err := a.Queries.ListHackatimeLinks(r.Context(), user.ID)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		claimed, err := a.Queries.ClaimedSecondsForUser(r.Context(), user.ID)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		totals, problem, err := a.hackatimeTotals(r, user, project, links, userLinks)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		if problem != "" {
			out.HackatimeError = problem
		} else {
			accounted, _ := accountedFor(submissions)
			unsubmitted := totals.unclaimed(accounted, int(claimed))
			// A hard reject means none of it can be shipped.
			if project.ResubmitBlockedAt != nil {
				unsubmitted = 0
			}
			ownerUnsubmitted := max(0, totals.User-int(claimed))
			minimum := shipMinimum(submissions)
			out.HackatimeSeconds = &totals.Project
			out.UnsubmittedSeconds = &unsubmitted
			out.MinShipSeconds = &minimum
			out.OwnerUnsubmittedSeconds = &ownerUnsubmitted
		}
	}
	respond.JSON(w, http.StatusOK, out)
}

func (a *API) createProject(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	var fields projectFields
	if !decode(w, r, &fields) {
		return
	}
	var project db.Project
	kind, status, problem := fields.apply(&project, nil)
	if problem != "" {
		respond.Error(w, status, problem)
		return
	}
	links, problem := cleanHackatimeProjects(fields.HackatimeProjects)
	if problem != "" {
		respond.Error(w, http.StatusUnprocessableEntity, problem)
		return
	}
	if len(links) > 0 && !kind.Hackatime() {
		respond.Error(w, http.StatusUnprocessableEntity, noHackatimeHere)
		return
	}

	tx, err := a.Pool.Begin(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := a.Queries.WithTx(tx)

	if _, err := q.LockUser(r.Context(), user.ID); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	project, err = projectkind.Create(r.Context(), q, db.CreateProjectParams{
		UserID:        user.ID,
		Name:          project.Name,
		Description:   project.Description,
		RepoUrl:       project.RepoUrl,
		DemoUrl:       project.DemoUrl,
		ScreenshotUrl: project.ScreenshotUrl,
		Category:      project.Category,
	}, kind)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if problem, err := setHackatimeLinks(r.Context(), q, project, links, nil); err != nil {
		respond.ServerError(w, r, err)
		return
	} else if problem != "" {
		respond.Error(w, http.StatusConflict, problem)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusCreated, toProjectJSON(project, links, nil))
}

func (a *API) updateProject(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	id, ok := idParam(w, r, "projectID")
	if !ok {
		return
	}
	var fields projectFields
	if !decode(w, r, &fields) {
		return
	}

	tx, err := a.Pool.Begin(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := a.Queries.WithTx(tx)

	if _, err := q.LockUser(r.Context(), user.ID); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	project, err := q.LockProject(r.Context(), db.LockProjectParams{ID: id, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That project doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	// A hard reject keeps the project as reviewers saw it, until HQ or an
	// admin undoes it.
	if project.ResubmitBlockedAt != nil {
		respond.Error(w, http.StatusForbidden, hardRejectedProblem)
		return
	}
	submissions, err := q.ListSubmissions(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	// Reviewers have to see the project as it was submitted.
	if hasPending(submissions) {
		respond.Error(w, http.StatusConflict, "This project is waiting for review, so it can't be changed until that's done.")
		return
	}

	// Its type and its journal mode can change until it's committed to them
	// (projectkind.MakerLocked, projectkind.ModeFixed).
	linked, err := q.ListProjectHackatimeLinks(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	entries, err := q.ListJournalEntries(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	before := project
	from := projectkind.Of(before)
	to, status, problem := fields.apply(&project, submissions)
	if problem != "" {
		respond.Error(w, status, problem)
		return
	}
	if to.Hardware() != from.Hardware() {
		if why := projectkind.MakerLocked(before, submissions, len(linked) > 0, len(entries) > 0); why != "" {
			respond.Error(w, http.StatusConflict, why)
			return
		}
	}
	var links []string
	if fields.HackatimeProjects != nil {
		if links, problem = cleanHackatimeProjects(fields.HackatimeProjects); problem != "" {
			respond.Error(w, http.StatusUnprocessableEntity, problem)
			return
		}
		if len(links) > 0 && to == projectkind.HardwareUnchosen {
			respond.Error(w, http.StatusUnprocessableEntity, noHackatimeYet)
			return
		}
		if len(links) > 0 && !to.Hackatime() {
			respond.Error(w, http.StatusUnprocessableEntity, noHackatimeHere)
			return
		}
	}
	project, err = projectkind.Save(r.Context(), q, before, project, to, false)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if fields.HackatimeProjects != nil && to.Hackatime() {
		_, paid := accountedFor(submissions)
		if problem, err := setHackatimeLinks(r.Context(), q, project, links, paid); err != nil {
			respond.ServerError(w, r, err)
			return
		} else if problem != "" {
			respond.Error(w, http.StatusConflict, problem)
			return
		}
	}
	if fields.HackatimeProjects == nil || !to.Hackatime() {
		links = linked
	}
	// Picking how a project a reviewer moved (or one from before journals)
	// tracks its time settles what its Hackatime projects do: written once, on
	// its latest ship, like the move's. Switching it after changes that when
	// they counted, or do now, so that's written too.
	legacy := projectkind.LegacyHackatime(before, len(links) > 0, submissions)
	if from.Hardware() && to.Hardware() && to != from && (from == projectkind.HardwareUnchosen || to.Hackatime() || legacy) && len(links) > 0 && len(submissions) > 0 {
		var cutoff *time.Time
		var seconds int
		if legacy && to == projectkind.HardwareJournalMd {
			cutoff = project.JournalsLiveAt
			tracked, _ := a.hackatimeBeforeJournals(r, user, project, links)
			accounted, _ := accountedFor(submissions)
			seconds = max(0, tracked-accounted)
		} else if seconds, err = a.unclaimedHackatime(r, user, project, links, submissions); err != nil {
			respond.ServerError(w, r, err)
			return
		}
		message := pickedModeMessage(to, links, seconds, cutoff)
		if _, err := q.AddShipEvent(r.Context(), db.AddShipEventParams{SubmissionID: submissions[0].ID, Kind: db.ShipEventKindNote,
			ActorID: &user.ID, Stage: submissions[0].Status, Message: &message}); err != nil {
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

// pickedModeMessage is what picking kind to means for a hardware project's
// Hackatime projects, links, with seconds on them that no ship claimed. With
// a cutoff, those are from before it and still count once
// (projectkind.LegacyHackatime).
func pickedModeMessage(to projectkind.Kind, links []string, seconds int, cutoff *time.Time) string {
	if to.Hackatime() {
		return "You picked Lapse / Hackatime, so " + countsAgain(links, seconds)
	}
	journal, picked := "your journal", "You picked your journal on Crossroads"
	if to == projectkind.HardwareJournalMd {
		journal, picked = "your JOURNAL.md", "You picked your JOURNAL.md"
	}
	message := picked + ", so Hackatime doesn't count on this hardware project."
	if seconds > 0 {
		unclaimed := joinList(links) + "'s " + hoursText(seconds)
		if len(links) > 1 {
			unclaimed = "The " + hoursText(seconds) + " on " + joinList(links)
		}
		message = picked + ". " + unclaimed + " that no ship claimed won't count on this hardware project. Write that work up in " + journal + " instead."
		if cutoff != nil {
			message = picked + ". " + unclaimed + " from before " + cutoff.Format("January 2") + " that no ship claimed still counts once, on your next ship. " + noHackatimeAfter
		}
	}
	stays, it := "stays", "it"
	if len(links) > 1 {
		stays, it = "stay", "them"
	}
	return fmt.Sprintf("%s %s %s locked to this project, so no other project can use %s.", message, joinList(links), stays, it)
}

func (a *API) deleteProject(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	id, ok := idParam(w, r, "projectID")
	if !ok {
		return
	}
	tx, err := a.Pool.Begin(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := a.Queries.WithTx(tx)

	if _, err := q.LockUser(r.Context(), user.ID); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	project, err := q.LockProject(r.Context(), db.LockProjectParams{ID: id, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That project doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	submissions, err := q.ListSubmissions(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if len(submissions) > 0 {
		respond.Error(w, http.StatusConflict, "Projects that have been submitted can't be deleted.")
		return
	}
	if err := q.DeleteProject(r.Context(), db.DeleteProjectParams{ID: project.ID, UserID: user.ID}); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// shipping is what shipping a project, or adding time to its ship in
// review, has to hold: the person and the project locked, so their
// submissions go one at a time and none of their projects, links or journal
// entries can change underneath (see INTERNALS.md, "Hours accounting"), and
// Hackatime's totals, unless the ship claims journal time.
type shipping struct {
	tx          pgx.Tx // the caller commits it, or rolls it back
	q           *db.Queries
	project     db.Project
	totals      hackatimeTotals
	submissions []db.Submission // the project's, newest first
	claimed     int             // what all the person's ships have claimed
}

// lockForShipping asks Hackatime about project before taking any locks (it
// can be slow), then locks the person and the project. A ship of journal time
// doesn't ask Hackatime. If something's wrong, it answers the request itself
// and ok is false.
func (a *API) lockForShipping(w http.ResponseWriter, r *http.Request, user *db.User, project db.Project, links []string) (s shipping, ok bool) {
	userLinks, err := a.Queries.ListHackatimeLinks(r.Context(), user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return s, false
	}
	totals, problem, err := hackatimeTotals{}, "", error(nil)
	if projectkind.Of(project).Hackatime() {
		totals, problem, err = a.hackatimeTotals(r, user, project, links, userLinks)
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return s, false
	}
	if problem != "" {
		respond.Error(w, http.StatusUnprocessableEntity, problem)
		return s, false
	}
	if totals.Convicted {
		respond.Error(w, http.StatusForbidden, "Hackatime has flagged your account, so you can't submit right now.")
		return s, false
	}

	tx, err := a.Pool.Begin(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return s, false
	}
	// Committed or rolled back by the caller once this returns ok.
	defer func() {
		if !ok {
			tx.Rollback(r.Context())
		}
	}()
	q := a.Queries.WithTx(tx)

	if _, err := q.LockUser(r.Context(), user.ID); err != nil {
		respond.ServerError(w, r, err)
		return s, false
	}
	project, err = q.LockProject(r.Context(), db.LockProjectParams{ID: project.ID, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That project doesn't exist.")
		return s, false
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return s, false
	}
	if project.ResubmitBlockedAt != nil {
		respond.Error(w, http.StatusForbidden, hardRejectedProblem)
		return s, false
	}
	lockedLinks, err := q.ListHackatimeLinks(r.Context(), user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return s, false
	}
	if !slices.Equal(lockedLinks, userLinks) {
		respond.Error(w, http.StatusConflict, "Your Hackatime projects just changed. Please try again.")
		return s, false
	}
	submissions, err := q.ListSubmissions(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return s, false
	}
	claimed, err := q.ClaimedSecondsForUser(r.Context(), user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return s, false
	}
	return shipping{tx: tx, q: q, project: project, totals: totals, submissions: submissions, claimed: int(claimed)}, true
}

// isReship says whether a project has been approved before, so shipping it
// again is a re-ship, which says what changed.
func isReship(submissions []db.Submission) bool {
	return slices.ContainsFunc(submissions, func(s db.Submission) bool {
		return s.Status == db.SubmissionStatusApproved
	})
}

// submit sends a project for review, counting the Hackatime time that hasn't
// been claimed yet (see hackatimeTotals.unclaimed), or for a hardware project
// the journal entries no ship has claimed yet (see journals.go). The body can name a
// special stamp to use on it: {"special_stamp_id": 1}. Shipping a project
// that's been approved before needs "changes": what's new since then.
func (a *API) submit(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	id, ok := idParam(w, r, "projectID")
	if !ok {
		return
	}
	var body struct {
		SpecialStampID    *int64 `json:"special_stamp_id"`
		NotesForReviewers string `json:"notes_for_reviewers"`
		Changes           string `json:"changes"`
	}
	if !decode(w, r, &body) {
		return
	}
	notes := strings.TrimSpace(body.NotesForReviewers)
	if len(notes) > 2000 {
		respond.Error(w, http.StatusUnprocessableEntity, "Keep the notes for reviewers under 2,000 characters.")
		return
	}
	changes := strings.TrimSpace(body.Changes)
	if len(changes) > 500 {
		respond.Error(w, http.StatusUnprocessableEntity, "Keep what changed under 500 characters.")
		return
	}
	project, err := a.Queries.GetProject(r.Context(), db.GetProjectParams{ID: id, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That project doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	links, err := a.Queries.ListProjectHackatimeLinks(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	kind := projectkind.Of(project)
	if kind == projectkind.HardwareUnchosen {
		respond.Error(w, http.StatusConflict, pickModeFirst)
		return
	}
	var missing []string
	if project.Description == "" {
		missing = append(missing, "a description")
	}
	if project.RepoUrl == nil {
		missing = append(missing, "a repo link")
	}
	if project.DemoUrl == nil {
		missing = append(missing, "a demo link")
	}
	if project.ScreenshotUrl == nil {
		missing = append(missing, "a screenshot")
	}
	if project.Category == nil && !kind.Hardware() {
		missing = append(missing, "a category")
	}
	if len(links) == 0 && kind.Hackatime() {
		missing = append(missing, "at least one Hackatime project")
	}
	if len(missing) > 0 {
		respond.Error(w, http.StatusUnprocessableEntity, "Before submitting, add "+joinList(missing)+".")
		return
	}
	// A JOURNAL.md mode project's repo needs one. The submission pins the
	// commit reviewers read it at (journalmd.go), found before
	// anything's locked: GitHub can be slow.
	journalMd := kind == projectkind.HardwareJournalMd
	var pin journalPin
	if journalMd {
		var status int
		var problem string
		if pin, status, problem = a.pinJournalMd(r.Context(), deref(project.RepoUrl)); problem != "" {
			respond.Error(w, status, problem)
			return
		}
	}

	// The repo's main language, for the review queue, asked for while
	// Hackatime is, and for hardware whether it's only CAD. If GitHub can't
	// say, the ship goes ahead without them.
	language := make(chan *string, 1)
	go func() { language <- a.repoLanguage(r.Context(), deref(project.RepoUrl)) }()
	cad := make(chan *bool, 1)
	if kind.Hardware() {
		go func() { cad <- a.cadOnly(r.Context(), deref(project.RepoUrl), deref(project.DemoUrl)) }()
	} else {
		cad <- nil
	}

	// A project that tracked on Hackatime before journals asks Hackatime too:
	// its ship counts the time from before then that no earlier ship claimed.
	legacy, before := false, 0
	if journalMd && len(links) > 0 {
		earlier, err := a.Queries.ListSubmissions(r.Context(), project.ID)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		if legacy = projectkind.LegacyHackatime(project, true, earlier); legacy {
			var problem string
			if before, problem = a.hackatimeBeforeJournals(r, user, project, links); problem != "" {
				respond.Error(w, http.StatusUnprocessableEntity, problem)
				return
			}
		}
	}
	sh, ok := a.lockForShipping(w, r, user, project, links)
	if !ok {
		return
	}
	defer sh.tx.Rollback(r.Context())
	q, project, submissions := sh.q, sh.project, sh.submissions
	// It's shipped as what it is now; one that changed while GitHub was asked
	// is shipped again.
	if projectkind.Of(project) != kind || projectkind.LegacyHackatime(project, len(links) > 0, submissions) != legacy {
		respond.Error(w, http.StatusConflict, "This project just changed. Try shipping it again.")
		return
	}
	if l := <-language; l != nil {
		if err := q.SetProjectRepoLanguage(r.Context(), db.SetProjectRepoLanguageParams{ID: project.ID, RepoLanguage: l}); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	// Its category is fixed once a ship has been approved.
	if c := <-cad; c != nil && !projectkind.TypeFixed(project, submissions) {
		project.Category = hardwareCategory(*c)
		if err := q.SetHardwareCategory(r.Context(), db.SetHardwareCategoryParams{ID: project.ID, Category: project.Category}); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	if hasPending(submissions) {
		respond.Error(w, http.StatusConflict, "This project is already waiting for review.")
		return
	}
	// Only a re-ship says what changed.
	if !isReship(submissions) {
		changes = ""
	} else if changes == "" {
		respond.Error(w, http.StatusUnprocessableEntity, "Say what changed since this project was last approved, so reviewers know what to look at.")
		return
	}
	accounted, _ := accountedFor(submissions)
	newSeconds := sh.totals.unclaimed(accounted, sh.claimed)
	var legacySeconds *int32
	switch {
	case journalMd: // it claims no time: reviewers read the JOURNAL.md and set the hours
		// A project that tracked on Hackatime before journals keeps its
		// Hackatime projects on the ship, with their time from before then
		// that no earlier ship claimed, for its reviewer to count too
		// (projectkind.LegacyHackatime).
		if legacy {
			legacySeconds = new(int32(max(0, before-accounted)))
		} else {
			links = []string{}
		}
		newSeconds = 0
	case kind.KeepsJournal():
		entries, err := q.ListJournalEntries(r.Context(), project.ID)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		newSeconds, links = unclaimedSeconds(entries), []string{}
		if newSeconds == 0 {
			respond.Error(w, http.StatusUnprocessableEntity, "There's no journal time on this project that hasn't been shipped yet. Write a journal entry about what you did, with how long it took.")
			return
		}
	case newSeconds == 0:
		if sh.totals.Project > accounted {
			respond.Error(w, http.StatusUnprocessableEntity, "This project's new time was also counted on another of your projects, which already claimed it, so there's nothing new to submit.")
		} else {
			respond.Error(w, http.StatusUnprocessableEntity, "There's no new Hackatime time on this project since it was last approved.")
		}
		return
	}
	// A JOURNAL.md ship claims no time, so it has no minimum.
	if minimum := shipMinimum(submissions); !journalMd && newSeconds < minimum {
		respond.Error(w, http.StatusUnprocessableEntity, fmt.Sprintf("A ship needs at least %s of new time, and this one has %s. Keep building, then ship it.", shortHours(minimum), shortHours(newSeconds)))
		return
	}

	if body.SpecialStampID != nil {
		stamp, err := q.LockSpecialStamp(r.Context(), db.LockSpecialStampParams{ID: *body.SpecialStampID, UserID: user.ID})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			respond.Error(w, http.StatusNotFound, "You don't have that special stamp.")
			return
		case err != nil:
			respond.ServerError(w, r, err)
			return
		case stamp.SpecialStamp.SubmissionID != nil:
			respond.Error(w, http.StatusConflict, "You've already used that special stamp.")
			return
		case stamp.Effect == db.SpecialStampEffectNone:
			respond.Error(w, http.StatusUnprocessableEntity, "That special stamp is just for collecting. It doesn't do anything on a submission.")
			return
		}
	}

	submission, err := q.CreateSubmission(r.Context(), db.CreateSubmissionParams{
		ProjectID:              project.ID,
		HackatimeProjects:      links,
		HackatimeSeconds:       int32(sh.totals.Project),
		NewSeconds:             int32(newSeconds),
		NotesForReviewers:      nonEmpty(notes),
		Changes:                nonEmpty(changes),
		Journal:                !kind.Hackatime(),
		JournalRepo:            nonEmpty(pin.Repo),
		JournalCommit:          nonEmpty(pin.Commit),
		LegacyHackatimeSeconds: legacySeconds,
	})
	if db.IsViolation(err, "submissions_one_pending_per_project") {
		respond.Error(w, http.StatusConflict, "This project is already waiting for review.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if kind.KeepsJournal() {
		if err := q.ClaimJournalEntries(r.Context(), db.ClaimJournalEntriesParams{SubmissionID: &submission.ID, ProjectID: project.ID}); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	if body.SpecialStampID != nil {
		if err := q.ApplySpecialStamp(r.Context(), db.ApplySpecialStampParams{ID: *body.SpecialStampID, SubmissionID: &submission.ID}); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	} else {
		// An Express stamp stuck on the project while nothing was in review
		// gives this ship priority.
		waiting, err := q.WaitingPriorityStamp(r.Context(), &project.ID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			respond.ServerError(w, r, err)
			return
		default:
			if err := q.ApplySpecialStamp(r.Context(), db.ApplySpecialStampParams{ID: waiting, SubmissionID: &submission.ID}); err != nil {
				respond.ServerError(w, r, err)
				return
			}
		}
	}
	if err := sh.tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusCreated, toSubmissionJSON(submission))
}

// recount adds the time a project's maker has tracked since shipping it to
// its ship in review, while it waits for a first review. The ship keeps its
// place in the queue (submitted_at doesn't change) and anything stuck on it;
// only the time it claims, counted the same way as shipping, goes up. A ship
// of journal time claims the entries written since.
func (a *API) recount(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	projectID, ok := idParam(w, r, "projectID")
	if !ok {
		return
	}
	submissionID, ok := idParam(w, r, "submissionID")
	if !ok {
		return
	}
	project, err := a.Queries.GetProject(r.Context(), db.GetProjectParams{ID: projectID, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That project doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	// A project can't be changed while it's in review, so these are the
	// links its ship counted.
	links, err := a.Queries.ListProjectHackatimeLinks(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}

	sh, ok := a.lockForShipping(w, r, user, project, links)
	if !ok {
		return
	}
	defer sh.tx.Rollback(r.Context())
	i := slices.IndexFunc(sh.submissions, func(s db.Submission) bool { return s.ID == submissionID })
	if i < 0 {
		respond.Error(w, http.StatusNotFound, "That ship doesn't exist.")
		return
	}
	s := sh.submissions[i]
	switch {
	// A hard reject waiting for its check looks like it's still waiting to
	// them (toSubmissionJSON), so it gets the same answer as a reviewer
	// being on it: they mustn't learn about the check from this.
	case s.Status == db.SubmissionStatusRejectCheck && s.ApprovedSeconds == nil,
		s.Status == db.SubmissionStatusPending && s.ClaimedBy != nil && s.ClaimExpiresAt != nil && s.ClaimExpiresAt.After(time.Now()):
		respond.Error(w, http.StatusConflict, "A reviewer is looking at this ship right now, so its time can't change. Try again later.")
		return
	case s.Status != db.SubmissionStatusPending:
		respond.Error(w, http.StatusConflict, "Time can only be added while a ship waits for its first review.")
		return
	// A ship claims its time from where its project's comes from, so one
	// moved between the two, or shipped before journals, can't add any. A
	// JOURNAL.md ship claims none: reviewers set its hours.
	case !projectkind.Of(sh.project).Makes(projectkind.OfShip(s)), projectkind.OfShip(s) == projectkind.JournalMdShip:
		respond.Error(w, http.StatusConflict, "Time can't be added to this ship. Ship again once it's been reviewed.")
		return
	}
	// Counted as if this ship were being shipped now: its own time is taken
	// back out of both limits first.
	accounted, _ := accountedFor(sh.submissions)
	newSeconds := sh.totals.unclaimed(accounted-int(s.NewSeconds), sh.claimed-int(s.NewSeconds))
	if s.Journal {
		// It claims the entries added since it shipped.
		if err := sh.q.ClaimJournalEntries(r.Context(), db.ClaimJournalEntriesParams{SubmissionID: &s.ID, ProjectID: sh.project.ID}); err != nil {
			respond.ServerError(w, r, err)
			return
		}
		total, err := sh.q.SubmissionJournalSeconds(r.Context(), &s.ID)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		if total <= int64(s.NewSeconds) {
			respond.Error(w, http.StatusUnprocessableEntity, "There's no new journal time on this project since it was shipped.")
			return
		}
		newSeconds = int(total)
	} else if newSeconds <= int(s.NewSeconds) {
		respond.Error(w, http.StatusUnprocessableEntity, "There's no new Hackatime time on this project since it was shipped.")
		return
	}
	updated, err := sh.q.UpdateSubmissionTime(r.Context(), db.UpdateSubmissionTimeParams{
		ID: s.ID, HackatimeSeconds: int32(sh.totals.Project), NewSeconds: int32(newSeconds),
	})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	seconds := int32(newSeconds)
	if _, err := sh.q.AddShipEvent(r.Context(), db.AddShipEventParams{
		SubmissionID: s.ID, Kind: db.ShipEventKindTimeUpdated, ActorID: &user.ID, Stage: db.SubmissionStatusPending, Seconds: &seconds,
	}); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := sh.tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toSubmissionJSON(updated))
}

type hackatimeProjectJSON struct {
	Name      string `json:"name"`
	Seconds   int    `json:"seconds"`
	ProjectID *int64 `json:"project_id"` // the project it counts toward, if any
	// Locked: that project's time doesn't come from Hackatime, so it's
	// locked to it and counts for nothing.
	Locked bool `json:"locked,omitempty"`
}

// listHackatimeProjects lists the signed-in person's Hackatime projects with
// their time since the event started, for picking which to link.
func (a *API) listHackatimeProjects(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	stats, problem := a.hackatimeStats(r, user, nil, a.HoursStart)
	if problem != "" {
		respond.Error(w, http.StatusUnprocessableEntity, problem)
		return
	}
	links, err := a.Queries.ListHackatimeLinks(r.Context(), user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	projects, err := a.Queries.ListProjects(r.Context(), user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	hackatimeHere := map[int64]bool{}
	for _, p := range projects {
		hackatimeHere[p.ID] = projectkind.Of(p).Hackatime()
	}
	linkedTo := map[string]int64{}
	for _, link := range links {
		linkedTo[link.HackatimeProject] = link.ProjectID
	}
	out := []hackatimeProjectJSON{}
	for _, p := range stats.Projects {
		project := hackatimeProjectJSON{Name: p.Name, Seconds: p.Seconds}
		if id, ok := linkedTo[p.Name]; ok {
			project.ProjectID, project.Locked = &id, !hackatimeHere[id]
		}
		out = append(out, project)
	}
	respond.JSON(w, http.StatusOK, out)
}

// hackatimeTotals asks Hackatime for the time on a project's links and on all
// of its owner's links, each since its project's time starts counting. If
// Hackatime fails, it returns a problem to show them.
func (a *API) hackatimeTotals(r *http.Request, user *db.User, project db.Project, projectLinks []string,
	userLinks []db.ProjectHackatimeProject) (hackatimeTotals, string, error) {
	stats, problem := a.hackatimeStats(r, user, projectLinks, project.CountsFrom(a.HoursStart))
	if problem != "" {
		return hackatimeTotals{}, problem, nil
	}
	totals := hackatimeTotals{Project: stats.Seconds, User: stats.Seconds, Convicted: stats.Convicted}
	if len(userLinks) > len(projectLinks) {
		groups, err := a.linksByStart(r.Context(), user.ID, userLinks)
		if err != nil {
			return hackatimeTotals{}, "", err
		}
		totals.User = 0
		for _, g := range groups {
			all, problem := a.hackatimeStats(r, user, g.links, g.start)
			if problem != "" {
				return hackatimeTotals{}, problem, nil
			}
			totals.User += all.Seconds
		}
	}
	return totals, "", nil
}

// linkGroup is Hackatime projects whose time counts from the same moment.
type linkGroup struct {
	start time.Time
	links []string
}

// linksByStart groups someone's Hackatime links by when their projects' time
// starts counting (see db.Project.CountsFrom), since Hackatime totals time
// from one moment at a time. Time that counted toward links in two groups at
// once is then counted in both, which only loosens the owner's limit a little.
func (a *API) linksByStart(ctx context.Context, userID int64, links []db.ProjectHackatimeProject) ([]linkGroup, error) {
	projects, err := a.Queries.ListProjects(ctx, userID)
	if err != nil {
		return nil, err
	}
	starts := map[int64]time.Time{}
	for _, p := range projects {
		starts[p.ID] = p.CountsFrom(a.HoursStart)
	}
	var groups []linkGroup
	for _, link := range links {
		start := starts[link.ProjectID]
		i := slices.IndexFunc(groups, func(g linkGroup) bool { return g.start.Equal(start) })
		if i < 0 {
			i = len(groups)
			groups = append(groups, linkGroup{start: start})
		}
		groups[i].links = append(groups[i].links, link.HackatimeProject)
	}
	return groups, nil
}

// hackatimeBeforeJournals is the Hackatime time on a project's links from
// when its time starts counting until journals went live, for
// projectkind.LegacyHackatime. If Hackatime can't say, problem says why.
func (a *API) hackatimeBeforeJournals(r *http.Request, user *db.User, project db.Project, links []string) (seconds int, problem string) {
	start, cutoff := project.CountsFrom(a.HoursStart), *project.JournalsLiveAt
	if user.SlackID == nil || !cutoff.After(start) {
		return 0, hackatimeProblem(user, nil)
	}
	spans, err := a.Hackatime.Spans(r.Context(), *user.SlackID, links, start, cutoff)
	for _, s := range spans {
		seconds += int(s.End.Sub(s.Start).Seconds())
	}
	return seconds, hackatimeProblem(user, err)
}

// hackatimeStats asks Hackatime for user's time since start on projects (or
// on everything, if projects is empty). If that fails, it returns a problem to
// show them instead.
func (a *API) hackatimeStats(r *http.Request, user *db.User, projects []string, start time.Time) (hackatime.Stats, string) {
	if user.SlackID == nil {
		return hackatime.Stats{}, hackatimeProblem(user, nil)
	}
	stats, err := a.Hackatime.Stats(r.Context(), *user.SlackID, projects, start)
	return stats, hackatimeProblem(user, err)
}

// hackatimeProblem is what to tell user when Hackatime couldn't be asked
// about them (err, or no Slack ID to ask with), or "" if it could.
func hackatimeProblem(user *db.User, err error) string {
	switch {
	case user.SlackID == nil:
		return "Link Slack to your Hack Club account first. That's how we find you on Hackatime."
	case errors.Is(err, hackatime.ErrNoAccount):
		return "We couldn't find a Hackatime account for your Slack. Sign in to Hackatime with the same Slack account."
	case errors.Is(err, hackatime.ErrPrivate):
		return "Your Hackatime stats are private. Turn on public stats in your Hackatime settings so we can count your hours."
	case err != nil:
		log.Printf("hackatime for user %d: %v", user.ID, err)
		return "Couldn't reach Hackatime. Please try again in a bit."
	}
	return ""
}

// joinList joins items like "a, b and c".
func joinList(items []string) string {
	if len(items) == 1 {
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}
