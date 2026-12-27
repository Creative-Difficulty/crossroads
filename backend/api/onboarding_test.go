package api_test

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/db/dbtest"
)

type onboarding struct {
	Stage  string `json:"stage"`
	Ticket *struct {
		Destination string `json:"destination"`
		WeeklyHours int    `json:"weekly_hours"`
		Punch       string `json:"punch"`
		ProjectID   *int64 `json:"project_id"`
	} `json:"ticket"`
	Steps []struct {
		ID       string `json:"id"`
		Required bool   `json:"required"`
		Done     bool   `json:"done"`
		Problem  string `json:"problem"`
	} `json:"steps"`
	Error string `json:"error"`
}

// done lists the steps that are.
func (o onboarding) done() string {
	var ids []string
	for _, s := range o.Steps {
		if s.Done {
			ids = append(ids, s.ID)
		}
	}
	return strings.Join(ids, " ")
}

func ticketAnswers() map[string]any {
	return map[string]any{
		"destination": "trip", "weekly_hours": 8, "punch": "star",
		"project": map[string]any{"name": "Night Train", "description": "A game", "category": "game"},
	}
}

func TestOnboarding(t *testing.T) {
	e := newEnv(t)
	user := e.newUser(t, "UNEW")

	var me struct {
		Onboarding string `json:"onboarding"`
	}
	e.mustCall(t, user, http.StatusOK, "GET", "/api/me", nil, &me)
	if me.Onboarding != "new" {
		t.Fatalf("someone new is at %q", me.Onboarding)
	}
	var got onboarding
	e.mustCall(t, user, http.StatusOK, "GET", "/api/onboarding", nil, &got)
	if got.Stage != "new" || got.Ticket != nil || len(got.Steps) != 0 {
		t.Fatalf("before answering: %+v", got)
	}
	// Nothing to finish yet.
	if status := e.call(t, user, "POST", "/api/onboarding/finish", nil, nil); status != http.StatusConflict {
		t.Errorf("finishing before starting: got %d, want 409", status)
	}

	// The answers make their ticket and their project.
	e.hackatime.private["UNEW"] = true
	e.mustCall(t, user, http.StatusOK, "POST", "/api/onboarding", ticketAnswers(), &got)
	if got.Stage != "setup" || got.Ticket == nil || got.Ticket.ProjectID == nil || got.Ticket.Punch != "star" || got.Ticket.WeeklyHours != 8 {
		t.Fatalf("after answering: %+v", got)
	}
	if got.done() != "slack project" {
		t.Errorf("done after answering: %q", got.done())
	}
	projects, err := e.queries.ListProjects(context.Background(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 || projects[0].Name != "Night Train" || projects[0].Category == nil || *projects[0].Category != "game" {
		t.Fatalf("projects: %+v", projects)
	}

	// Hackatime is required, and says what's wrong with it.
	user = e.reload(t, user)
	got = onboarding{}
	if status := e.call(t, user, "POST", "/api/onboarding/finish", nil, &got); status != http.StatusConflict || !strings.Contains(got.Error, "private") {
		t.Errorf("finishing without Hackatime: %d %q", status, got.Error)
	}
	delete(e.hackatime.private, "UNEW")
	e.hackatime.set("UNEW", "night-train", 3600)
	e.mustCall(t, user, http.StatusOK, "PATCH", "/api/projects/"+itoa(projects[0].ID), map[string]any{"hackatime_projects": []string{"night-train"}}, nil)
	e.mustCall(t, user, http.StatusOK, "POST", "/api/me/profile-public", nil, nil)
	user = e.reload(t, user)
	// What Hackatime said a moment ago is reused for a while...
	e.mustCall(t, user, http.StatusOK, "GET", "/api/onboarding", nil, &got)
	if got.done() != "slack project link profile" {
		t.Errorf("done before asking Hackatime again: %q", got.done())
	}
	// ...unless the page asks for a fresh look.
	e.mustCall(t, user, http.StatusOK, "GET", "/api/onboarding?fresh=1", nil, &got)
	if got.done() != "slack hackatime project link profile" {
		t.Errorf("done after everything: %q", got.done())
	}

	// Finishing twice is the same as once.
	for range 2 {
		e.mustCall(t, user, http.StatusOK, "POST", "/api/onboarding/finish", nil, &got)
		if got.Stage != "done" || len(got.Steps) != 0 {
			t.Fatalf("after finishing: %+v", got)
		}
		user = e.reload(t, user)
	}
}

// The optional steps can be left.
func TestOnboardingFinishesWithOnlyTheRequiredSteps(t *testing.T) {
	e := newEnv(t)
	user := e.newUser(t, "U1")
	e.hackatime.set("U1", "anything", 60)
	answers := ticketAnswers()
	delete(answers, "project") // they don't know what they're building yet
	var got onboarding
	e.mustCall(t, user, http.StatusOK, "POST", "/api/onboarding", answers, &got)
	if got.Ticket.ProjectID != nil || got.done() != "slack hackatime" {
		t.Fatalf("without a project: %+v", got)
	}
	e.mustCall(t, e.reload(t, user), http.StatusOK, "POST", "/api/onboarding/finish", nil, &got)
	if got.Stage != "done" {
		t.Errorf("stage %q", got.Stage)
	}
}

// Sending the answers again, or twice at the same moment, makes one ticket
// and one project.
func TestOnboardingOnlyCountsOnce(t *testing.T) {
	e := newEnv(t)
	user := e.newUser(t, "U1")
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if status := e.call(t, user, "POST", "/api/onboarding", ticketAnswers(), nil); status != http.StatusOK {
				t.Errorf("got %d", status)
			}
		})
	}
	wg.Wait()
	other := ticketAnswers()
	other["punch"], other["project"] = "cat", map[string]any{"name": "Another"}
	var got onboarding
	e.mustCall(t, e.reload(t, user), http.StatusOK, "POST", "/api/onboarding", other, &got)
	if got.Ticket.Punch != "star" {
		t.Errorf("a second answer changed the punch to %q", got.Ticket.Punch)
	}
	projects, err := e.queries.ListProjects(context.Background(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 {
		t.Errorf("%d projects, want 1", len(projects))
	}
}

// A hardware project tracks its time the way they picked, or in a journal on
// Crossroads if they didn't say.
func TestOnboardingHardware(t *testing.T) {
	e := newEnv(t)
	for mode, want := range map[string]string{"": "crossroads", "crossroads": "crossroads", "hackatime": "hackatime", "journal_md": "journal_md"} {
		user := e.newUser(t, "U"+mode)
		answers := ticketAnswers()
		project := map[string]any{"name": "Lamp", "hardware": true}
		if mode != "" {
			project["journal_mode"] = mode
		}
		answers["project"] = project
		e.mustCall(t, user, http.StatusOK, "POST", "/api/onboarding", answers, nil)
		projects, err := e.queries.ListProjects(context.Background(), user.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(projects) != 1 || !projects[0].Hardware || deref(projects[0].JournalMode) != want {
			t.Errorf("picked %q: %+v, want %s", mode, projects, want)
		}
	}
}

// Someone who made a project before answering keeps just that one.
func TestOnboardingKeepsTheProjectYouHave(t *testing.T) {
	e := newEnv(t)
	user := e.newUser(t, "U1")
	e.hackatime.set("U1", "anything", 60)
	e.createProject(t, user, map[string]any{"name": "Mine already"})
	var got onboarding
	e.mustCall(t, user, http.StatusOK, "POST", "/api/onboarding", ticketAnswers(), &got)
	if got.Ticket.ProjectID != nil || got.done() != "slack hackatime project" {
		t.Errorf("%+v", got)
	}
	projects, err := e.queries.ListProjects(context.Background(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 {
		t.Errorf("%d projects, want 1", len(projects))
	}
}

func TestOnboardingValidation(t *testing.T) {
	e := newEnv(t)
	user := e.newUser(t, "U1")
	for field, bad := range map[string]any{
		"destination": "moon", "weekly_hours": 0, "punch": "skull",
		"project": map[string]any{"name": " "},
	} {
		answers := ticketAnswers()
		answers[field] = bad
		var got onboarding
		if status := e.call(t, user, "POST", "/api/onboarding", answers, &got); status != http.StatusUnprocessableEntity || got.Error == "" {
			t.Errorf("%s %v: got %d %q, want 422", field, bad, status, got.Error)
		}
	}
	answers := ticketAnswers()
	answers["weekly_hours"] = 41
	if status := e.call(t, user, "POST", "/api/onboarding", answers, nil); status != http.StatusUnprocessableEntity {
		t.Errorf("41 hours: got %d, want 422", status)
	}
	if stage := e.reload(t, user).OnboardingStage; stage != db.OnboardingStageNew {
		t.Errorf("bad answers moved them to %q", stage)
	}
	if status := e.call(t, nil, "POST", "/api/onboarding", ticketAnswers(), nil); status != http.StatusUnauthorized {
		t.Errorf("signed out: got %d, want 401", status)
	}
}

func TestOnboardingWithoutSlack(t *testing.T) {
	e := newEnv(t)
	user := e.newUser(t, "")
	var got onboarding
	e.mustCall(t, user, http.StatusOK, "POST", "/api/onboarding", ticketAnswers(), &got)
	if got.done() != "project" || !strings.Contains(got.Steps[1].Problem, "Slack") {
		t.Errorf("%+v", got)
	}
	if status := e.call(t, e.reload(t, user), "POST", "/api/onboarding/finish", nil, nil); status != http.StatusConflict {
		t.Errorf("finishing without Slack: got %d, want 409", status)
	}
}

func TestStaffArentOnboarded(t *testing.T) {
	for role, want := range map[db.UserRole]db.OnboardingStage{
		db.UserRoleParticipant: db.OnboardingStageNew,
		db.UserRoleReviewer:    db.OnboardingStageDone,
		db.UserRoleAdmin:       db.OnboardingStageDone,
		db.UserRoleSuperadmin:  db.OnboardingStageDone,
	} {
		if got := auth.ToMeJSON(&db.User{Role: role, OnboardingStage: db.OnboardingStageNew}).Onboarding; got != want {
			t.Errorf("a new %s is at %q, want %q", role, got, want)
		}
	}
}

// Everyone here before migration 86 is done, with their row left as it was;
// everyone after it is new.
func TestOnboardingMigrationLeavesEveryoneAlone(t *testing.T) {
	pool := dbtest.New(t)
	ctx := context.Background()
	file, err := os.ReadFile("../db/migrations/00086_onboarding.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, down, _ := strings.Cut(string(file), "-- +goose Down")
	exec := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(down)
	exec("insert into users (hca_id, email, name, updated_at) values ('old', 'a@example.com', 'Old', '2026-11-06')")
	exec(up)
	exec("insert into users (hca_id, email, name) values ('new', 'b@example.com', 'New')")
	for id, want := range map[string]string{"old": "done", "new": "new"} {
		var stage string
		if err := pool.QueryRow(ctx, "select onboarding_stage::text from users where hca_id = $1", id).Scan(&stage); err != nil {
			t.Fatal(err)
		}
		if stage != want {
			t.Errorf("%s: %q, want %q", id, stage, want)
		}
	}
	var untouched bool
	if err := pool.QueryRow(ctx, "select updated_at = '2026-11-06' from users where hca_id = 'old'").Scan(&untouched); err != nil {
		t.Fatal(err)
	}
	if !untouched {
		t.Error("the migration changed updated_at")
	}
}
