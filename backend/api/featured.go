package api

// The Stamp of Excellence and the featured train.
//
// A reviewer awards a project the Stamp of Excellence from its review page
// (POST /review/projects/{id}/excellence). The stamp goes to the project's
// owner already stuck on that project. Unlike other stamps, they can take it
// off again (DELETE /special-stamps/{id}/placement) and stick it back on, but
// only on the project it was awarded to (placeStamp checks). The award type
// is the special stamp type marked reviewer_award (migration 61).
//
// Home's featured train (GET /featured-projects) carries the projects most
// recently awarded one, up to featuredMax. When fewer than featuredMin have
// one, the most recently approved projects fill it up to featuredMin.

import (
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

const (
	featuredMin = 5
	featuredMax = 10
)

// Where an awarded stamp first sits on the project's postcard (0-1 across
// and down): by the right-hand edge, clear of the postmark in the top
// corner. Its owner can move it from there.
const (
	awardX = 0.93
	awardY = 0.56
)

type featuredOwnerJSON struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"` // the name profiles show (publicName)
	SlackID *string `json:"slack_id"`
}

// featuredProjectJSON is a project on the featured train: what its car
// shows, all of it already public on its owner's profile.
type featuredProjectJSON struct {
	ID              int64             `json:"id"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	RepoURL         *string           `json:"repo_url"`
	DemoURL         *string           `json:"demo_url"`
	ScreenshotURL   *string           `json:"screenshot_url"`
	ApprovedSeconds int64             `json:"approved_seconds"`
	Owner           featuredOwnerJSON `json:"owner"`
	// It has a Stamp of Excellence; false for one filling the train.
	Excellent bool              `json:"excellent"`
	Stamps    []placedStampJSON `json:"stamps"`
}

// featuredProjects is GET /featured-projects: the featured train, in order.
func (a *API) featuredProjects(w http.ResponseWriter, r *http.Request) {
	awarded, err := a.Queries.ListAwardedProjects(r.Context(), featuredMax)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	out := []featuredProjectJSON{}
	ids := []int64{}
	for _, row := range awarded {
		out = append(out, toFeaturedJSON(row.Project, row.OwnerName, row.OwnerNameCustomized, row.OwnerSlackID, row.ApprovedSeconds, true))
		ids = append(ids, row.Project.ID)
	}
	if len(out) < featuredMin {
		filling, err := a.Queries.ListRecentlyApprovedProjects(r.Context(), db.ListRecentlyApprovedProjectsParams{
			Exclude: ids, MaxRows: int32(featuredMin - len(out)),
		})
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		for _, row := range filling {
			out = append(out, toFeaturedJSON(row.Project, row.OwnerName, row.OwnerNameCustomized, row.OwnerSlackID, row.ApprovedSeconds, false))
			ids = append(ids, row.Project.ID)
		}
	}

	stamps, err := a.Queries.ListStampsOnProjects(r.Context(), ids)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	on := map[int64][]placedStampJSON{}
	for _, row := range stamps {
		id := *row.SpecialStamp.ProjectID
		on[id] = append(on[id], toPlacedStampJSON(row.SpecialStamp, row.SpecialStampType))
	}
	for i := range out {
		if s := on[out[i].ID]; s != nil {
			out[i].Stamps = s
		}
	}
	respond.JSON(w, http.StatusOK, out)
}

func toFeaturedJSON(p db.Project, name string, customized bool, slackID *string, approved int64, excellent bool) featuredProjectJSON {
	return featuredProjectJSON{
		ID: p.ID, Name: p.Name, Description: p.Description, RepoURL: p.RepoUrl, DemoURL: p.DemoUrl,
		ScreenshotURL: p.ScreenshotUrl, ApprovedSeconds: approved,
		Owner:     featuredOwnerJSON{ID: p.UserID, Name: publicName(name, customized), SlackID: slackID},
		Excellent: excellent, Stamps: []placedStampJSON{},
	}
}

// excellenceJSON is a project's Stamp of Excellence, as its review page
// shows it.
type excellenceJSON struct {
	StampID   int64     `json:"stamp_id"`
	AwardedBy *string   `json:"awarded_by"` // the reviewer's name
	AwardedAt time.Time `json:"awarded_at"`
}

// projectExcellence is the project's award, or nil if it hasn't one.
func (a *API) projectExcellence(r *http.Request, q *db.Queries, projectID int64) (*excellenceJSON, error) {
	row, err := q.GetProjectAward(r.Context(), &projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &excellenceJSON{StampID: row.SpecialStamp.ID, AwardedBy: row.AwardedByName, AwardedAt: row.SpecialStamp.AcquiredAt}, nil
}

// awardExcellence is POST /review/projects/{projectID}/excellence: a
// reviewer gives the project the Stamp of Excellence, stuck straight onto
// it. → 201 excellenceJSON; 409 if it already has one.
func (a *API) awardExcellence(w http.ResponseWriter, r *http.Request) {
	reviewer := auth.User(r.Context())
	if p := permissionsOf(reviewer); !p.any() {
		respond.Error(w, http.StatusForbidden, "Only reviewers can award the Stamp of Excellence.")
		return
	}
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

	project, err := q.GetAnyProject(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That project doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if project.UserID == reviewer.ID {
		respond.Error(w, http.StatusForbidden, "You can't award your own project.")
		return
	}
	if project.ResubmitBlockedAt != nil {
		respond.Error(w, http.StatusConflict, "That project was hard-rejected, so it can't be featured.")
		return
	}
	if has, err := a.projectExcellence(r, q, project.ID); err != nil {
		respond.ServerError(w, r, err)
		return
	} else if has != nil {
		respond.Error(w, http.StatusConflict, "That project already has the Stamp of Excellence.")
		return
	}
	awardType, err := q.GetReviewerAwardType(r.Context())
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusConflict, "No stamp type is set up as the Stamp of Excellence.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if _, err := q.ClaimSpecialStampSupply(r.Context(), awardType.ID); errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusConflict, "The Stamp of Excellence has run out. An admin can raise its supply cap.")
		return
	} else if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	stamp, err := q.AwardSpecialStamp(r.Context(), db.AwardSpecialStampParams{
		UserID: project.UserID, SpecialStampTypeID: awardType.ID, GrantedBy: &reviewer.ID, ProjectID: &project.ID,
		PosX: new(float32(awardX)), PosY: new(float32(awardY)),
	})
	if db.IsViolation(err, "special_stamps_one_award_per_project") {
		respond.Error(w, http.StatusConflict, "That project already has the Stamp of Excellence.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusCreated, excellenceJSON{StampID: stamp.ID, AwardedBy: &reviewer.Name, AwardedAt: stamp.AcquiredAt})
}

// revokeExcellence is DELETE /review/projects/{projectID}/excellence: takes
// the award back, for one given by mistake. Only an admin or the reviewer
// who awarded it. → 204.
func (a *API) revokeExcellence(w http.ResponseWriter, r *http.Request) {
	viewer := auth.User(r.Context())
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

	award, err := q.GetProjectAward(r.Context(), &id)
	if errors.Is(err, pgx.ErrNoRows) {
		w.WriteHeader(http.StatusNoContent) // nothing to take back
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	by := award.SpecialStamp.GrantedBy
	if !viewer.Role.IsAdmin() && (by == nil || *by != viewer.ID) {
		respond.Error(w, http.StatusForbidden, "Only an admin or the reviewer who awarded it can take it back.")
		return
	}
	stamp, err := q.RevokeProjectAward(r.Context(), &id)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := q.ReturnSpecialStampSupply(r.Context(), stamp.SpecialStampTypeID); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// unplaceStamp is DELETE /special-stamps/{stampID}/placement: takes a Stamp
// of Excellence off its project, back into its owner's box. Every other
// stamp stays where it was stuck. → 200 specialStampJSON.
func (a *API) unplaceStamp(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	id, ok := idParam(w, r, "stampID")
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

	locked, err := q.LockSpecialStamp(r.Context(), db.LockSpecialStampParams{ID: id, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "You don't have that special stamp.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	stamp := locked.SpecialStamp
	if stamp.AwardedProjectID == nil {
		respond.Error(w, http.StatusConflict, "Stamps stay on the project they're stuck on. Only the Stamp of Excellence comes off.")
		return
	}
	if stamp.ProjectID != nil {
		if stamp, err = q.UnplaceSpecialStamp(r.Context(), stamp.ID); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	t, err := q.GetSpecialStampType(r.Context(), stamp.SpecialStampTypeID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toSpecialStampJSON(stamp, t))
}
