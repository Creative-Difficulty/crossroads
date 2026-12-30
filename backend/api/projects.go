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
	// A hard reject stopped it being shipped again, until HQ or an admin
	// allows it.
	ResubmitBlocked bool      `json:"resubmit_blocked"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`

	// Only on GET /projects/{id}, fresh from Hackatime. If Hackatime couldn't
	// be asked, HackatimeError says why instead.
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
	p := projectJSON{
		ID:                project.ID,
		Name:              project.Name,
		Description:       project.Description,
		RepoURL:           project.RepoUrl,
		DemoURL:           project.DemoUrl,
		ScreenshotURL:     project.ScreenshotUrl,
		Category:          project.Category,
		RepoLanguage:      nonEmpty(deref(project.RepoLanguage)),
		Hardware:          project.Hardware,
		HackatimeProjects: links,
		CreatedAt:         project.CreatedAt,
		UpdatedAt:         project.UpdatedAt,
		ResubmitBlocked:   project.ResubmitBlockedAt != nil,
		Submissions:       []submissionJSON{},
	}
	if p.HackatimeProjects == nil {
		p.HackatimeProjects = []string{}
	}
	for _, s := range submissions {
		if s.Status == db.SubmissionStatusApproved {
			p.ApprovedSeconds += int(*s.ApprovedSeconds)
		}
		p.Submissions = append(p.Submissions, toSubmissionJSON(s))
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
		ID:                s.ID,
		Status:            participantStatus(s.Status),
		HackatimeProjects: s.HackatimeProjects,
		HackatimeSeconds:  s.HackatimeSeconds,
		NewSeconds:        s.NewSeconds,
		ApprovedSeconds:   s.ApprovedSeconds,
		Feedback:          s.Feedback,
		NotesForReviewers: s.NotesForReviewers,
		Changes:           s.Changes,
		SubmittedAt:       s.SubmittedAt,
		CountedAt:         s.CountedAt,
		ReviewedAt:        s.ReviewedAt,
	}
}

// accountedFor looks at a project's submissions and returns how much of its
// Hackatime time its approved submissions and its ship in review have
// covered, including time a reviewer didn't accept, and every Hackatime
// project paid out on it.
func accountedFor(submissions []db.Submission) (seconds int, paid map[string]bool) {
	paid = map[string]bool{}
	for _, s := range submissions {
		if s.Status == db.SubmissionStatusRejected {
			continue
		}
		seconds += int(s.NewSeconds)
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

// projectCategories are what sort of software project it can be, as the API
// names them, in the order they're shown.
var projectCategories = []string{"website", "webapp", "game", "cli", "api", "other"}

// projectFields is the body of POST and PATCH /projects. Fields left out
// aren't changed. A URL or the category set to "" is cleared.
// hackatime_projects replaces the whole list. Switching between software and
// hardware clears the category, and hardware projects can't be given one.
type projectFields struct {
	Name              *string  `json:"name"`
	Description       *string  `json:"description"`
	RepoURL           *string  `json:"repo_url"`
	DemoURL           *string  `json:"demo_url"`
	ScreenshotURL     *string  `json:"screenshot_url"`
	Category          *string  `json:"category"`
	Hardware          *bool    `json:"hardware"`
	HackatimeProjects []string `json:"hackatime_projects"`
}

// apply copies the fields that were sent onto project. It returns a problem to
// show the person if the result isn't valid.
func (f projectFields) apply(project *db.Project) string {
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
			return link.label + " has to start with http:// or https://."
		}
		*link.field = &value
	}
	if f.Hardware != nil && *f.Hardware != project.Hardware {
		project.Hardware, project.Category = *f.Hardware, nil
	}
	if f.Category != nil {
		switch category := strings.TrimSpace(*f.Category); {
		case category == "":
			project.Category = nil
		case project.Hardware:
			return "Hardware projects don't have a category."
		case !slices.Contains(projectCategories, category):
			return "Pick one of the categories: " + strings.Join(projectCategories, ", ") + "."
		default:
			project.Category = &category
		}
	}
	switch {
	case project.Name == "":
		return "Give the project a name."
	case len(project.Name) > 100:
		return "Keep the name under 100 characters."
	case len(project.Description) > 5000:
		return "Keep the description under 5,000 characters."
	}
	return ""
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
	have, err := q.ListProjectHackatimeLinks(ctx, project.ID)
	if err != nil {
		return "", err
	}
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
		err := q.LinkHackatimeProject(ctx, db.LinkHackatimeProjectParams{UserID: project.UserID, HackatimeProject: name, ProjectID: project.ID})
		if db.IsViolation(err, "project_hackatime_projects_pkey") {
			return fmt.Sprintf("%s already counts toward another of your projects.", name), nil
		}
		if err != nil {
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

	if len(links) > 0 {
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
	if problem := fields.apply(&project); problem != "" {
		respond.Error(w, http.StatusUnprocessableEntity, problem)
		return
	}
	links, problem := cleanHackatimeProjects(fields.HackatimeProjects)
	if problem != "" {
		respond.Error(w, http.StatusUnprocessableEntity, problem)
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
	project, err = q.CreateProject(r.Context(), db.CreateProjectParams{
		UserID:        user.ID,
		Name:          project.Name,
		Description:   project.Description,
		RepoUrl:       project.RepoUrl,
		DemoUrl:       project.DemoUrl,
		ScreenshotUrl: project.ScreenshotUrl,
		Category:      project.Category,
		Hardware:      project.Hardware,
	})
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

	if problem := fields.apply(&project); problem != "" {
		respond.Error(w, http.StatusUnprocessableEntity, problem)
		return
	}
	project, err = q.UpdateProject(r.Context(), db.UpdateProjectParams{
		ID:            project.ID,
		UserID:        user.ID,
		Name:          project.Name,
		Description:   project.Description,
		RepoUrl:       project.RepoUrl,
		DemoUrl:       project.DemoUrl,
		ScreenshotUrl: project.ScreenshotUrl,
		Category:      project.Category,
		Hardware:      project.Hardware,
	})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if fields.HackatimeProjects != nil {
		links, problem := cleanHackatimeProjects(fields.HackatimeProjects)
		if problem != "" {
			respond.Error(w, http.StatusUnprocessableEntity, problem)
			return
		}
		// A hard-rejected project keeps its Hackatime projects, so their time
		// can't be shipped again on another project.
		if project.ResubmitBlockedAt != nil {
			have, err := q.ListProjectHackatimeLinks(r.Context(), project.ID)
			if err != nil {
				respond.ServerError(w, r, err)
				return
			}
			if !sameNames(have, links) {
				respond.Error(w, http.StatusConflict, "This project was rejected and can't be shipped again, so its Hackatime projects can't change.")
				return
			}
		}
		_, paid := accountedFor(submissions)
		if problem, err := setHackatimeLinks(r.Context(), q, project, links, paid); err != nil {
			respond.ServerError(w, r, err)
			return
		} else if problem != "" {
			respond.Error(w, http.StatusConflict, problem)
			return
		}
	}
	links, err := q.ListProjectHackatimeLinks(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toProjectJSON(project, links, submissions))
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
// submissions go one at a time and none of their projects or links can change
// underneath (see INTERNALS.md, "Hours accounting"), and Hackatime's totals.
type shipping struct {
	tx          pgx.Tx // the caller commits it, or rolls it back
	q           *db.Queries
	project     db.Project
	totals      hackatimeTotals
	submissions []db.Submission // the project's, newest first
	claimed     int             // what all the person's ships have claimed
}

// lockForShipping asks Hackatime about project before taking any locks (it
// can be slow), then locks the person and the project. If something's wrong,
// it answers the request itself and ok is false.
func (a *API) lockForShipping(w http.ResponseWriter, r *http.Request, user *db.User, project db.Project, links []string) (s shipping, ok bool) {
	userLinks, err := a.Queries.ListHackatimeLinks(r.Context(), user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return s, false
	}
	totals, problem, err := a.hackatimeTotals(r, user, project, links, userLinks)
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
		respond.Error(w, http.StatusForbidden, "This project was rejected and can't be shipped again. If you think that's a mistake, ask an organizer.")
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
// been claimed yet (see hackatimeTotals.unclaimed). The body can name a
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
	if project.Category == nil && !project.Hardware {
		missing = append(missing, "a category")
	}
	if len(links) == 0 {
		missing = append(missing, "at least one Hackatime project")
	}
	if len(missing) > 0 {
		respond.Error(w, http.StatusUnprocessableEntity, "Before submitting, add "+joinList(missing)+".")
		return
	}

	// The repo's main language, for the review queue, asked for while
	// Hackatime is, and for hardware whether it's only CAD. If GitHub can't
	// say, the ship goes ahead without them.
	// Capture the URLs before replacing project with the locked row below.
	repoURL, demoURL := deref(project.RepoUrl), deref(project.DemoUrl)
	language := make(chan *string, 1)
	go func() { language <- a.repoLanguage(r.Context(), repoURL) }()
	cad := make(chan *bool, 1)
	if project.Hardware {
		go func() { cad <- a.cadOnly(r.Context(), repoURL, demoURL) }()
	} else {
		cad <- nil
	}

	sh, ok := a.lockForShipping(w, r, user, project, links)
	if !ok {
		return
	}
	defer sh.tx.Rollback(r.Context())
	q, project, submissions := sh.q, sh.project, sh.submissions
	if l := <-language; l != nil {
		if err := q.SetProjectRepoLanguage(r.Context(), db.SetProjectRepoLanguageParams{ID: project.ID, RepoLanguage: l}); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	if c := <-cad; c != nil && project.Hardware {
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
	if newSeconds == 0 {
		if sh.totals.Project > accounted {
			respond.Error(w, http.StatusUnprocessableEntity, "This project's new time was also counted on another of your projects, which already claimed it, so there's nothing new to submit.")
		} else {
			respond.Error(w, http.StatusUnprocessableEntity, "There's no new Hackatime time on this project since it was last approved.")
		}
		return
	}
	if minimum := shipMinimum(submissions); newSeconds < minimum {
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
		ProjectID:         project.ID,
		HackatimeProjects: links,
		HackatimeSeconds:  int32(sh.totals.Project),
		NewSeconds:        int32(newSeconds),
		NotesForReviewers: nonEmpty(notes),
		Changes:           nonEmpty(changes),
	})
	if db.IsViolation(err, "submissions_one_pending_per_project") {
		respond.Error(w, http.StatusConflict, "This project is already waiting for review.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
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
	// Keep the reservation from the insert through the first scheduler tick.
	// If nobody can receive it, publish it to the queue in this same commit.
	if _, err := nextWaiter(r.Context(), q, submission.ID, user.ID, project.Hardware); errors.Is(err, pgx.ErrNoRows) {
		if err := q.EndOffering(r.Context(), submission.ID); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	} else if err != nil {
		respond.ServerError(w, r, err)
		return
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
// only the time it claims, counted the same way as shipping, goes up.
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
	}
	// Counted as if this ship were being shipped now: its own time is taken
	// back out of both limits first.
	accounted, _ := accountedFor(sh.submissions)
	newSeconds := sh.totals.unclaimed(accounted-int(s.NewSeconds), sh.claimed-int(s.NewSeconds))
	if newSeconds <= int(s.NewSeconds) {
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
	linkedTo := map[string]int64{}
	for _, link := range links {
		linkedTo[link.HackatimeProject] = link.ProjectID
	}
	out := []hackatimeProjectJSON{}
	for _, p := range stats.Projects {
		project := hackatimeProjectJSON{Name: p.Name, Seconds: p.Seconds}
		if id, ok := linkedTo[p.Name]; ok {
			project.ProjectID = &id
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

// hackatimeStats asks Hackatime for user's time since start on projects (or
// on everything, if projects is empty). If that fails, it returns a problem to
// show them instead.
func (a *API) hackatimeStats(r *http.Request, user *db.User, projects []string, start time.Time) (hackatime.Stats, string) {
	if user.SlackID == nil {
		return hackatime.Stats{}, "Link Slack to your Hack Club account first. That's how we find you on Hackatime."
	}
	stats, err := a.Hackatime.Stats(r.Context(), *user.SlackID, projects, start)
	switch {
	case errors.Is(err, hackatime.ErrNoAccount):
		return stats, "We couldn't find a Hackatime account for your Slack. Sign in to Hackatime with the same Slack account."
	case errors.Is(err, hackatime.ErrPrivate):
		return stats, "Your Hackatime stats are private. Turn on public stats in your Hackatime settings so we can count your hours."
	case err != nil:
		log.Printf("hackatime stats for user %d: %v", user.ID, err)
		return stats, "Couldn't reach Hackatime. Please try again in a bit."
	}
	return stats, ""
}

// joinList joins items like "a, b and c".
func joinList(items []string) string {
	if len(items) == 1 {
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}
