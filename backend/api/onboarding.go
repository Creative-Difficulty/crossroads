package api

// Getting started (the platform's /start page). Someone new answers a few
// questions before they sign in, and the answers become their train ticket:
// POST /onboarding saves them, and starts the project they named. After that
// a short list of setup steps is left, worked out here from how things really
// are rather than from what they've clicked. Only what tracking hours can't
// do without is required.
//
// People from before this existed are at stage done (migration 86), so none
// of it ever asks them anything. Neither does it ask staff (auth.ToMeJSON).

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/projectkind"
	"github.com/scherepi/crossroads-backend/respond"
)

// The answers a ticket can have. The table's checks list the same ones.
var (
	onboardingDestinations = []string{"trip", "shop"}
	onboardingPunches      = []string{"star", "heart", "bolt", "moon", "flower", "cat"}
)

const maxWeeklyHours = 40

type onboardingStepJSON struct {
	ID       string `json:"id"` // slack, hackatime, project, link or profile
	Required bool   `json:"required"`
	Done     bool   `json:"done"`
	// Why it isn't done, where there's something to say.
	Problem string `json:"problem,omitempty"`
}

type onboardingTicketJSON struct {
	Destination string `json:"destination"`
	WeeklyHours int16  `json:"weekly_hours"`
	Punch       string `json:"punch"`
	ProjectID   *int64 `json:"project_id"`
}

type onboardingJSON struct {
	Stage db.OnboardingStage `json:"stage"`
	// Null until they've picked it up, and for people from before tickets.
	Ticket *onboardingTicketJSON `json:"ticket"`
	// In order. Empty unless they're at stage setup.
	Steps []onboardingStepJSON `json:"steps"`
}

// How long onboarding trusts what Hackatime said. The setup page asks every few
// seconds while someone is on the Hackatime step, so without this every new
// person would be a steady stream of requests to Hackatime.
const hackatimeCheckTTL = 30 * time.Second

// hackatimeCheckCache keeps the Hackatime step's answer (the problem, or ""
// when it's fine) per Slack ID for hackatimeCheckTTL. The zero value is ready.
type hackatimeCheckCache struct {
	mu      sync.Mutex
	entries map[string]hackatimeCheck
}

type hackatimeCheck struct {
	problem string
	at      time.Time
}

func (c *hackatimeCheckCache) get(slackID string, now time.Time) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[slackID]
	if !ok || now.Sub(entry.at) >= hackatimeCheckTTL {
		return "", false
	}
	return entry.problem, true
}

func (c *hackatimeCheckCache) put(slackID, problem string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]hackatimeCheck{}
	}
	if len(c.entries) >= 1000 { // drop what's expired, so it can't grow forever
		for id, entry := range c.entries {
			if now.Sub(entry.at) >= hackatimeCheckTTL {
				delete(c.entries, id)
			}
		}
	}
	c.entries[slackID] = hackatimeCheck{problem, now}
}

// hackatimeProblem is what's wrong with someone's Hackatime, or "". Unless
// fresh, an answer from the last hackatimeCheckTTL is reused. Without a Slack
// ID there's nothing to ask, so that's never cached.
func (a *API) hackatimeProblem(r *http.Request, user *db.User, fresh bool) string {
	if user.SlackID == nil {
		_, problem := a.hackatimeStats(r, user, nil, a.HoursStart)
		return problem
	}
	now := time.Now()
	if !fresh {
		if problem, ok := a.hackatimeChecks.get(*user.SlackID, now); ok {
			return problem
		}
	}
	_, problem := a.hackatimeStats(r, user, nil, a.HoursStart)
	a.hackatimeChecks.put(*user.SlackID, problem, now)
	return problem
}

// onboardingState is where user is. It asks Hackatime (or what it last said,
// unless fresh), if they're setting up.
func (a *API) onboardingState(r *http.Request, user *db.User, fresh bool) (onboardingJSON, error) {
	out := onboardingJSON{Stage: user.OnboardingStage, Steps: []onboardingStepJSON{}}
	row, err := a.Queries.GetOnboarding(r.Context(), user.ID)
	switch {
	case err == nil:
		out.Ticket = &onboardingTicketJSON{row.Destination, row.WeeklyHours, row.Punch, row.ProjectID}
	case !errors.Is(err, pgx.ErrNoRows):
		return out, err
	}
	if user.OnboardingStage != db.OnboardingStageSetup {
		return out, nil
	}
	progress, err := a.Queries.GetOnboardingProgress(r.Context(), user.ID)
	if err != nil {
		return out, err
	}
	problem := a.hackatimeProblem(r, user, fresh)
	out.Steps = []onboardingStepJSON{
		{ID: "slack", Required: true, Done: user.SlackID != nil},
		{ID: "hackatime", Required: true, Done: problem == "", Problem: problem},
		{ID: "project", Done: progress.HasProject},
		{ID: "link", Done: progress.HasLink},
		{ID: "profile", Done: user.ProfilePublicAt != nil},
	}
	return out, nil
}

// respondOnboarding sends where user is. ?fresh=1 asks Hackatime again rather
// than reusing its last answer: the setup page's "Check now", and coming back
// to the tab.
func (a *API) respondOnboarding(w http.ResponseWriter, r *http.Request, user *db.User) {
	state, err := a.onboardingState(r, user, r.URL.Query().Get("fresh") == "1")
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, state)
}

// getOnboarding is GET /onboarding.
func (a *API) getOnboarding(w http.ResponseWriter, r *http.Request) {
	a.respondOnboarding(w, r, auth.User(r.Context()))
}

// startOnboarding is POST /onboarding: the answers from /start. Only the
// first counts. Sent again (a reload on the way back from signing in, or
// someone who's been here all along), it changes nothing and says where they
// are, so it's always safe to send. "project" is left out by anyone who
// doesn't know what they're building yet, and isn't made for anyone who
// already has a project.
func (a *API) startOnboarding(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.User(ctx)
	var body struct {
		Destination string         `json:"destination"`
		WeeklyHours int            `json:"weekly_hours"`
		Punch       string         `json:"punch"`
		Project     *projectFields `json:"project"`
	}
	if !decode(w, r, &body) {
		return
	}
	if user.OnboardingStage != db.OnboardingStageNew {
		a.respondOnboarding(w, r, user)
		return
	}
	problem := ""
	switch {
	case !slices.Contains(onboardingDestinations, body.Destination):
		problem = "Pick where you're headed: the trip or the shop."
	case body.WeeklyHours < 1 || body.WeeklyHours > maxWeeklyHours:
		problem = "Pick between 1 and 40 hours a week."
	case !slices.Contains(onboardingPunches, body.Punch):
		problem = "Pick a shape for your punch."
	}
	var project db.Project
	var kind projectkind.Kind
	if problem == "" && body.Project != nil {
		kind, _, problem = body.Project.apply(&project, nil)
	}
	if problem != "" {
		respond.Error(w, http.StatusUnprocessableEntity, problem)
		return
	}

	updated, err := a.saveOnboarding(ctx, user.ID, db.CreateOnboardingParams{
		UserID: user.ID, Destination: body.Destination, WeeklyHours: int16(body.WeeklyHours), Punch: body.Punch,
	}, project, kind)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	a.respondOnboarding(w, r, &updated)
}

// saveOnboarding gives someone their ticket, and makes project, of kind kind,
// if it has a name. The lock on their row makes a second request at the same moment wait,
// and then find there's nothing left to do.
func (a *API) saveOnboarding(ctx context.Context, userID int64, answers db.CreateOnboardingParams, project db.Project, kind projectkind.Kind) (db.User, error) {
	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		return db.User{}, err
	}
	defer tx.Rollback(ctx)
	q := a.Queries.WithTx(tx)
	user, err := q.LockUser(ctx, userID)
	if err != nil || user.OnboardingStage != db.OnboardingStageNew {
		return user, err
	}
	if project.Name != "" {
		progress, err := q.GetOnboardingProgress(ctx, userID)
		if err != nil {
			return user, err
		}
		if !progress.HasProject {
			made, err := projectkind.Create(ctx, q, db.CreateProjectParams{
				UserID: userID, Name: project.Name, Description: project.Description,
				RepoUrl: project.RepoUrl, DemoUrl: project.DemoUrl, ScreenshotUrl: project.ScreenshotUrl,
				Category: project.Category,
			}, kind)
			if err != nil {
				return user, err
			}
			answers.ProjectID = &made.ID
		}
	}
	if _, err := q.CreateOnboarding(ctx, answers); err != nil {
		return user, err
	}
	user, err = q.SetOnboardingStage(ctx, db.SetOnboardingStageParams{ID: userID, OnboardingStage: db.OnboardingStageSetup})
	if err != nil {
		return user, err
	}
	return user, tx.Commit(ctx)
}

// finishOnboarding is POST /onboarding/finish: puts the setup list away for
// good. The required steps have to be done; the rest can be left.
func (a *API) finishOnboarding(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user := auth.User(ctx)
	var body struct{}
	if !decode(w, r, &body) {
		return
	}
	switch user.OnboardingStage {
	case db.OnboardingStageNew:
		respond.Error(w, http.StatusConflict, "Pick up your ticket first.")
		return
	case db.OnboardingStageDone:
		a.respondOnboarding(w, r, user)
		return
	}
	state, err := a.onboardingState(r, user, true) // finishing always asks Hackatime itself
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	for _, step := range state.Steps {
		if step.Required && !step.Done {
			problem := step.Problem
			if problem == "" {
				problem = "Link Slack to your Hack Club account first."
			}
			respond.Error(w, http.StatusConflict, problem)
			return
		}
	}
	updated, err := a.markOnboardingDone(ctx, user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	a.respondOnboarding(w, r, &updated)
}

// markOnboardingDone stamps when they finished and marks them done, together, so
// a failure halfway never leaves one without the other.
func (a *API) markOnboardingDone(ctx context.Context, userID int64) (db.User, error) {
	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		return db.User{}, err
	}
	defer tx.Rollback(ctx)
	q := a.Queries.WithTx(tx)
	if err := q.FinishOnboarding(ctx, userID); err != nil {
		return db.User{}, err
	}
	user, err := q.SetOnboardingStage(ctx, db.SetOnboardingStageParams{ID: userID, OnboardingStage: db.OnboardingStageDone})
	if err != nil {
		return db.User{}, err
	}
	return user, tx.Commit(ctx)
}
