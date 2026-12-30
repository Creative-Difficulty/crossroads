package api

// Reviewers fixing a project's demo link, screenshot and category, or moving
// it between the software and hardware queues, so a ship that only needs a
// better link doesn't have to be rejected and shipped again, and the review
// queues and their filters stay right.

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

// reviewerEditProject is PATCH /review/projects/{id}
// {"demo_url": "https://...", "screenshot_url": "https://...", "category": "game", "hardware": false}:
// anyone who can review changes a shipped project's demo link, screenshot
// or category, or moves it to the other queue, even while it's in review.
// Fields left out aren't changed; none can be emptied. Moving it clears the
// category; one moved to hardware gets "cad" if its repo is only CAD.
// Each change goes on the timeline of the project's latest ship as a comment
// the maker sees, saying what it was before. Not a review: it isn't paid.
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
	if body.Hardware != nil && *body.Hardware && !found.Hardware {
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
	if problem := (projectFields{DemoURL: body.DemoURL, ScreenshotURL: body.ScreenshotURL, Category: body.Category, Hardware: body.Hardware}).apply(&project); problem != "" {
		respond.Error(w, http.StatusUnprocessableEntity, problem)
		return
	}
	if project.Hardware && !before.Hardware && cad != nil {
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
	case before.Hardware != project.Hardware:
		// Its category went with the move, so only one given with it is news.
		changes = append(changes, "the project to "+kindLabel(project.Hardware)+" (it was "+kindLabel(before.Hardware)+")")
		if project.Category != nil && !project.Hardware {
			changes = append(changes, "the category to "+categoryLabels[*project.Category])
		}
	case deref(before.Category) != deref(project.Category):
		change := "the category to " + categoryLabels[*project.Category]
		if before.Category != nil {
			change += " (it was " + categoryLabels[*before.Category] + ")"
		}
		changes = append(changes, change)
	}
	if len(changes) > 0 {
		project, err = q.UpdateProject(r.Context(), db.UpdateProjectParams{
			ID: project.ID, UserID: project.UserID, Name: project.Name, Description: project.Description,
			RepoUrl: project.RepoUrl, DemoUrl: project.DemoUrl, ScreenshotUrl: project.ScreenshotUrl, Category: project.Category,
			Hardware: project.Hardware,
		})
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		message := "A reviewer changed " + strings.Join(changes, " and ") + "."
		if _, err := q.AddShipEvent(r.Context(), db.AddShipEventParams{SubmissionID: submissions[0].ID, Kind: db.ShipEventKindComment,
			ActorID: &reviewer.ID, Stage: submissions[0].Status, Message: &message}); err != nil {
			respond.ServerError(w, r, err)
			return
		}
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
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toProjectJSON(project, links, submissions))
}

// categoryLabels are the categories as makers see them.
var categoryLabels = map[string]string{"website": "Website", "webapp": "Webapp", "game": "Game", "cli": "CLI", "api": "API", "other": "Other", cadCategory: "CAD"}

// kindLabel is software or hardware, as makers see it.
func kindLabel(hardware bool) string {
	if hardware {
		return "Hardware"
	}
	return "Software"
}

func orNone(s *string) string {
	if s == nil || *s == "" {
		return "empty"
	}
	return *s
}
