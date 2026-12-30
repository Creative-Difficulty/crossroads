package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/lapse"
	"github.com/scherepi/crossroads-backend/respond"
)

// Lapse (lapse.hackclub.com) records someone's screen while they work, and
// sends that time to Hackatime when they publish the timelapse onto a
// Hackatime project. Hardware has no editor plugin, so it's how hardware
// time gets into Hackatime with something to show for it. Reviewers watch
// the timelapses on the ship's Hackatime projects (found through Lapse:
// public ones, and unlisted ones too with a program key) and the ones its
// maker linked (any, unlisted included).
// Timelapse time only counts through Hackatime: adding it on top would count
// it twice.

// maxLinkedTimelapses is how many timelapses one project can link.
const maxLinkedTimelapses = 100

type timelapseJSON struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	URL          string    `json:"url"`          // its page on Lapse
	PlaybackURL  string    `json:"playback_url"` // an MP4; empty while it renders
	ThumbnailURL string    `json:"thumbnail_url"`
	Visibility   string    `json:"visibility"` // PUBLIC, UNLISTED or FAILED_PROCESSING
	Blocker      string    `json:"blocker,omitempty"`
	Seconds      int       `json:"seconds"` // time it tracked, not the video's length
	CreatedAt    time.Time `json:"created_at"`
	// The Hackatime project Lapse lists it under, if it was found that way.
	HackatimeProject string `json:"hackatime_project,omitempty"`
	// Its maker linked it to the project themselves.
	Linked      bool   `json:"linked"`
	OwnerHandle string `json:"owner_handle"`
	// Lapse says it's the maker's, by Slack ID or Hackatime account.
	OwnerMatches bool `json:"owner_matches"`
	// Published before this ship's time started: an earlier ship's.
	Earlier bool `json:"earlier,omitempty"`
}

type lapseReportJSON struct {
	Timelapses []timelapseJSON `json:"timelapses"`
	// Time tracked by the timelapses from this ship's window.
	Seconds int `json:"seconds"`
	// Linked timelapses Lapse no longer has (deleted, or taken down).
	Missing []string `json:"missing,omitempty"`
	Error   string   `json:"error,omitempty"`
	// Whether unlisted timelapses on its Hackatime projects were looked for
	// too (a program key), or only public ones.
	ListsUnlisted bool `json:"lists_unlisted"`
}

// lapseEvidence asks Lapse for a project's timelapses: the linked ones, and
// the public ones on its Hackatime projects. hackatimeUserID waits for the
// person's Hackatime account number, which comes from Hackatime; "" skips
// the Hackatime projects. since marks the ones from earlier ships.
func (a *API) lapseEvidence(ctx context.Context, user db.User, projects []string, linked []db.ProjectTimelapse,
	hackatimeUserID func() string, since time.Time) *lapseReportJSON {
	report := &lapseReportJSON{Timelapses: []timelapseJSON{}}
	if a.Lapse == nil {
		report.Error = "Lapse isn't set up on this server."
		return report
	}
	report.ListsUnlisted = a.Lapse.ListsUnlisted()
	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		byID   = map[string]*timelapseJSON{}
		errs   []error
		hktID  string
		hktSet bool
	)
	add := func(t lapse.Timelapse, project string, isLinked bool) {
		mu.Lock()
		defer mu.Unlock()
		if j, ok := byID[t.ID]; ok {
			j.Linked = j.Linked || isLinked
			j.HackatimeProject = cmp.Or(j.HackatimeProject, project)
			return
		}
		byID[t.ID] = &timelapseJSON{
			ID: t.ID, Name: t.Name, URL: a.Lapse.URL(t.ID), PlaybackURL: t.PlaybackURL, ThumbnailURL: t.ThumbnailURL,
			Visibility: t.Visibility, Blocker: t.Blocker, Seconds: t.Seconds, CreatedAt: t.CreatedAt,
			HackatimeProject: project, Linked: isLinked, OwnerHandle: t.Owner.Handle,
			Earlier: t.CreatedAt.Before(since),
		}
	}
	owners := map[string]lapse.Owner{}
	for _, l := range linked {
		wg.Go(func() {
			t, err := a.Lapse.Get(ctx, l.LapseID)
			mu.Lock()
			switch {
			case errors.Is(err, lapse.ErrNotFound):
				report.Missing = append(report.Missing, l.LapseID)
			case err != nil:
				errs = append(errs, err)
			default:
				owners[t.ID] = t.Owner
			}
			mu.Unlock()
			if err == nil {
				add(t, "", true)
			}
		})
	}
	wg.Go(func() {
		id := hackatimeUserID()
		mu.Lock()
		hktID, hktSet = id, true
		mu.Unlock()
		if id == "" {
			return
		}
		var inner sync.WaitGroup
		for _, p := range projects {
			inner.Go(func() {
				found, err := a.Lapse.ForProject(ctx, id, p)
				if err != nil {
					mu.Lock()
					errs = append(errs, err)
					mu.Unlock()
					return
				}
				for _, t := range found {
					mu.Lock()
					owners[t.ID] = t.Owner
					mu.Unlock()
					add(t, p, false)
				}
			})
		}
		inner.Wait()
	})
	wg.Wait()

	slackID := deref(user.SlackID)
	for id, j := range byID {
		o := owners[id]
		j.OwnerMatches = (slackID != "" && o.SlackID == slackID) || (hktSet && hktID != "" && o.HackatimeID == hktID)
		report.Timelapses = append(report.Timelapses, *j)
		if !j.Earlier {
			report.Seconds += j.Seconds
		}
	}
	slices.SortFunc(report.Timelapses, func(x, y timelapseJSON) int { return x.CreatedAt.Compare(y.CreatedAt) })
	slices.Sort(report.Missing)
	if len(errs) > 0 {
		report.Error = "Couldn't ask Lapse about every timelapse: " + errs[0].Error()
	}
	return report
}

// lapseChecks are the review checks on a ship's timelapses. Only ones that
// actually fail send it to the fraud check: Lapse being down doesn't.
func lapseChecks(report *lapseReportJSON, hardware bool) []check {
	var checks []check
	if report == nil {
		return nil
	}
	var notTheirs, withheld []string
	linked := false
	for _, t := range report.Timelapses {
		linked = linked || t.Linked
		if t.Linked && !t.OwnerMatches {
			notTheirs = append(notTheirs, fmt.Sprintf("%q (%s, by %s)", t.Name, t.ID, t.OwnerHandle))
		}
		if t.Blocker != "" {
			withheld = append(withheld, fmt.Sprintf("%q (%s): %s", t.Name, t.ID, t.Blocker))
		}
	}
	if linked {
		c := check{ID: "lapse_owner", Name: "Their linked timelapses are their own", Fraud: true, Severity: "critical", Status: passIf(len(notTheirs) == 0)}
		if len(notTheirs) > 0 {
			c.Summary = "Lapse says these belong to someone else: " + strings.Join(notTheirs, "; ")
		}
		checks = append(checks, c)
	}
	if len(withheld) > 0 {
		checks = append(checks, check{ID: "lapse_withheld", Name: "Lapse hasn't withheld any of their timelapses", Fraud: true,
			Severity: "critical", Status: "fail", Summary: "Lapse's staff withheld " + strings.Join(withheld, "; ")})
	}
	if hardware {
		c := check{ID: "lapse_recorded", Name: "Hardware time has Lapse timelapses", Severity: "warn"}
		switch {
		case report.Seconds > 0:
			c.Status = "pass"
		case report.Error != "" && len(report.Timelapses) == 0:
			c.Status, c.Summary = "inconclusive", report.Error
		default:
			c.Status = "fail"
			c.Summary = "No timelapses from this ship's time, on its Hackatime projects or linked to it. Ask how the time was tracked."
			if !report.ListsUnlisted {
				c.Summary = "No timelapses from this ship's time, on its Hackatime projects (public ones) or linked to it. Ask how the time was tracked."
			}
		}
		checks = append(checks, c)
	}
	return checks
}

// ownedProject returns the signed-in person's project from the URL, or
// writes the error.
func (a *API) ownedProject(w http.ResponseWriter, r *http.Request) (db.Project, bool) {
	user := auth.User(r.Context())
	id, ok := idParam(w, r, "projectID")
	if !ok {
		return db.Project{}, false
	}
	project, err := a.Queries.GetProject(r.Context(), db.GetProjectParams{ID: id, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That project doesn't exist.")
		return project, false
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return project, false
	}
	return project, true
}

// hackatimeUserID returns someone's Hackatime account number, or "" if
// Hackatime can't say.
func (a *API) hackatimeUserID(ctx context.Context, user db.User) string {
	if user.SlackID == nil || a.Hackatime == nil {
		return ""
	}
	stats, err := a.Hackatime.Stats(ctx, *user.SlackID, nil, a.HoursStart)
	if err != nil {
		return ""
	}
	return stats.UserID
}

// GET /projects/{projectID}/timelapses: the project's timelapses, as its
// reviewers will find them.
func (a *API) listProjectTimelapses(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	project, ok := a.ownedProject(w, r)
	if !ok {
		return
	}
	linked, err := a.Queries.ListProjectTimelapses(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	links, err := a.Queries.ListProjectHackatimeLinks(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	report := a.lapseEvidence(r.Context(), *user, links, linked,
		func() string { return a.hackatimeUserID(r.Context(), *user) }, time.Time{})
	respond.JSON(w, http.StatusOK, report)
}

// POST /projects/{projectID}/timelapses {"link"}: links one of the person's
// Lapse timelapses to the project.
func (a *API) linkTimelapse(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	project, ok := a.ownedProject(w, r)
	if !ok {
		return
	}
	var body struct {
		Link string `json:"link"`
	}
	if !decode(w, r, &body) {
		return
	}
	id := lapse.ParseID(body.Link)
	if id == "" {
		respond.Error(w, http.StatusBadRequest, "That isn't a Lapse timelapse link. It should look like https://lapse.hackclub.com/timelapse/…")
		return
	}
	if a.Lapse == nil {
		respond.Error(w, http.StatusServiceUnavailable, "Lapse isn't set up on this server.")
		return
	}
	t, err := a.Lapse.Get(r.Context(), id)
	if errors.Is(err, lapse.ErrNotFound) {
		respond.Error(w, http.StatusBadRequest, "Lapse doesn't have that timelapse. Publish it on Lapse first (unlisted is fine), and wait for it to finish rendering.")
		return
	}
	if err != nil {
		respond.Error(w, http.StatusBadGateway, "Couldn't ask Lapse about it. Try again in a minute.")
		return
	}
	if t.Visibility == "FAILED_PROCESSING" {
		respond.Error(w, http.StatusBadRequest, "That timelapse failed to render on Lapse.")
		return
	}
	theirs := user.SlackID != nil && t.Owner.SlackID == *user.SlackID
	if !theirs && t.Owner.HackatimeID != "" {
		theirs = t.Owner.HackatimeID == a.hackatimeUserID(r.Context(), *user)
	}
	if !theirs {
		respond.Error(w, http.StatusForbidden, "That timelapse isn't yours: its Lapse account isn't on your Slack or Hackatime account.")
		return
	}
	linked, err := a.Queries.ListProjectTimelapses(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if len(linked) >= maxLinkedTimelapses {
		respond.Error(w, http.StatusBadRequest, fmt.Sprintf("A project can link up to %d timelapses.", maxLinkedTimelapses))
		return
	}
	n, err := a.Queries.AddProjectTimelapse(r.Context(), db.AddProjectTimelapseParams{LapseID: id, ProjectID: project.ID, UserID: user.ID})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if n == 0 {
		existing, err := a.Queries.GetProjectTimelapse(r.Context(), id)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		if existing.ProjectID != project.ID {
			respond.Error(w, http.StatusConflict, "That timelapse is already linked to another project. Each timelapse can back one project.")
			return
		}
	}
	respond.JSON(w, http.StatusOK, map[string]string{"id": id})
}

// DELETE /projects/{projectID}/timelapses/{lapseID}: unlinks one, unless a
// ship of the project is being reviewed.
func (a *API) unlinkTimelapse(w http.ResponseWriter, r *http.Request) {
	project, ok := a.ownedProject(w, r)
	if !ok {
		return
	}
	submissions, err := a.Queries.ListSubmissions(r.Context(), project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	for _, s := range submissions {
		switch s.Status {
		case db.SubmissionStatusPending, db.SubmissionStatusFraudCheck, db.SubmissionStatusAwaitingHq:
			respond.Error(w, http.StatusConflict, "Reviewers are looking at these timelapses right now. You can remove them once your ship is reviewed.")
			return
		}
	}
	n, err := a.Queries.RemoveProjectTimelapse(r.Context(), db.RemoveProjectTimelapseParams{ProjectID: project.ID, LapseID: chi.URLParam(r, "lapseID")})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if n == 0 {
		respond.Error(w, http.StatusNotFound, "That timelapse isn't linked to this project.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
