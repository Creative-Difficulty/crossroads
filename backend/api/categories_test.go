package api_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type categorized struct {
	Category     *string `json:"category"`
	RepoLanguage *string `json:"repo_language"`
}

func TestProjectCategories(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	user := e.newUser(t, "U1")
	body := completeProject("racer")
	body["repo_url"] = "https://github.com/dev-example/racer"
	delete(body, "category")
	p := e.createProject(t, user, body)
	path := "/api/projects/" + itoa(p.ID)

	// It can't ship without one.
	e.hackatime.set("U1", "racer", 3600)
	if status, _, problem := e.submit(t, user, p.ID); status != http.StatusUnprocessableEntity || !strings.Contains(problem.Error, "a category") {
		t.Fatalf("shipping without a category: got %d %q", status, problem.Error)
	}

	// Only the listed ones; "" clears it.
	e.mustCall(t, user, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{"category": "hardware"}, nil)
	var got categorized
	e.mustCall(t, user, http.StatusOK, "PATCH", path, map[string]any{"category": "cli"}, &got)
	if got.Category == nil || *got.Category != "cli" {
		t.Fatalf("after picking cli: %+v", got)
	}
	e.mustCall(t, user, http.StatusOK, "PATCH", path, map[string]any{"category": ""}, &got)
	if got.Category != nil {
		t.Fatalf("after clearing: %+v", got)
	}
	e.mustCall(t, user, http.StatusOK, "PATCH", path, map[string]any{"category": "webapp"}, &got)

	// Shipping asks GitHub for the repo's language.
	if got.RepoLanguage != nil {
		t.Fatalf("a language before shipping: %+v", got)
	}
	if status, _, problem := e.submit(t, user, p.ID); status != http.StatusCreated {
		t.Fatalf("shipping: got %d %q", status, problem.Error)
	}
	e.mustCall(t, user, http.StatusOK, "GET", path, nil, &got)
	if got.RepoLanguage == nil || *got.RepoLanguage == "" || *got.Category != "webapp" {
		t.Errorf("after shipping: %+v", got)
	}
}

// shipCategorized ships an hour of a new participant's project in category
// with its repo on the dev GitHub, and returns the ship and project.
func (e *env) shipCategorized(t *testing.T, slackID, category string) (ship, project int64) {
	t.Helper()
	user := e.newUser(t, slackID)
	body := projectNamed("p-"+slackID, "ht-"+slackID)
	body["repo_url"] = "https://github.com/dev-example/p-" + slackID
	body["category"] = category
	p := e.createProject(t, user, body)
	return e.submitHours(t, user, slackID, p, "ht-"+slackID, 3600), p.ID
}

func TestReviewQueueCategoriesAndLanguages(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	ctx := context.Background()
	ana := e.newStageReviewer(t, "UANA", true, false, false)
	game, gameProject := e.shipCategorized(t, "U1", "game")
	site, siteProject := e.shipCategorized(t, "U2", "website")
	// Shipped before projects had categories or languages.
	old, oldProject := e.shipCategorized(t, "U3", "cli")
	if _, err := e.pool.Exec(ctx, "update projects set category = null, repo_language = null where id = $1", oldProject); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, "update projects set repo_language = case id when $1 then 'Rust' else 'Go' end where id in ($1, $2)", gameProject, siteProject); err != nil {
		t.Fatal(err)
	}

	var queue struct {
		Items []struct {
			ID int64 `json:"id"`
			categorized
		} `json:"items"`
	}
	e.mustCall(t, ana, http.StatusOK, "GET", "/api/review/queue?stage=review", nil, &queue)
	byID := map[int64]categorized{}
	for _, item := range queue.Items {
		byID[item.ID] = item.categorized
	}
	if c := byID[game]; c.Category == nil || *c.Category != "game" || c.RepoLanguage == nil || *c.RepoLanguage != "Rust" {
		t.Errorf("the game in the queue: %+v", c)
	}
	if c := byID[old]; c.Category != nil || c.RepoLanguage != nil {
		t.Errorf("the old ship in the queue: %+v", c)
	}

	// Next keeps to the filters, "" meaning none, but a claim of your own
	// comes first whatever it is.
	next := func(filters map[string]any) int64 {
		t.Helper()
		body := map[string]any{"stage": "review"}
		for k, v := range filters {
			body[k] = v
		}
		var got struct {
			SubmissionID int64 `json:"submission_id"`
		}
		if status := e.call(t, ana, "POST", "/api/review/next", body, &got); status == http.StatusNoContent {
			return 0
		} else if status != http.StatusOK {
			t.Fatalf("Next with %v: got %d", filters, status)
		}
		return got.SubmissionID
	}
	release := func(id int64) {
		t.Helper()
		e.mustCall(t, ana, http.StatusNoContent, "DELETE", "/api/review/submissions/"+itoa(id)+"/claim", nil, nil)
	}
	if got := next(map[string]any{"categories": []string{"website"}}); got != site {
		t.Fatalf("Next in websites: got %d, want %d", got, site)
	}
	if got := next(map[string]any{"categories": []string{"game"}}); got != site {
		t.Errorf("Next in games while holding the website: got %d, want her claim %d", got, site)
	}
	release(site)
	if got := next(map[string]any{"categories": []string{""}}); got != old {
		t.Errorf("Next in uncategorized: got %d, want %d", got, old)
	}
	release(old)
	if got := next(map[string]any{"categories": []string{"cli", "api"}}); got != 0 {
		t.Errorf("Next in CLIs and APIs: got %d, want nothing", got)
	}
	if got := next(map[string]any{"languages": []string{"Go"}}); got != site {
		t.Errorf("Next in Go: got %d, want %d", got, site)
	}
	release(site)
	if got := next(map[string]any{"categories": []string{"game", "website"}, "languages": []string{"Rust"}}); got != game {
		t.Errorf("Next in Rust games and websites: got %d, want %d", got, game)
	}
	release(game)
	if got := next(nil); got != game {
		t.Errorf("Next with no filters: got %d, want the oldest, %d", got, game)
	}
	release(game)
	e.mustCall(t, ana, http.StatusUnprocessableEntity, "POST", "/api/review/next", map[string]any{"stage": "review", "categories": []string{"hardware"}}, nil)

	// Reviewers can fix a category, not clear it, and the maker is told.
	path := "/api/review/projects/" + itoa(oldProject)
	e.mustCall(t, ana, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{"category": ""}, nil)
	e.mustCall(t, ana, http.StatusUnprocessableEntity, "PATCH", path, map[string]any{"category": "hardware"}, nil)
	var fixed categorized
	e.mustCall(t, ana, http.StatusOK, "PATCH", path, map[string]any{"category": "api"}, &fixed)
	if fixed.Category == nil || *fixed.Category != "api" {
		t.Fatalf("after fixing: %+v", fixed)
	}
	e.mustCall(t, ana, http.StatusOK, "PATCH", path, map[string]any{"category": "webapp"}, nil)
	var detail reviewDetail
	e.mustCall(t, ana, http.StatusOK, "GET", "/api/review/submissions/"+itoa(old), nil, &detail)
	var notes []string
	for _, ev := range detail.Events {
		if ev.Kind == "comment" && ev.Message != nil {
			notes = append(notes, *ev.Message)
		}
	}
	if !slices.Equal(notes, []string{"A reviewer changed the category to API.", "A reviewer changed the category to Webapp (it was API)."}) {
		t.Errorf("notes to the maker: %q", notes)
	}

	// Languages GitHub didn't give at shipping are filled in for ships
	// waiting; a repo that isn't on GitHub has none to give.
	if _, err := e.pool.Exec(ctx, "update projects set repo_language = null where id = $1", gameProject); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, "update projects set repo_url = 'https://gitlab.com/someone/thing' where id = $1", siteProject); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, "update projects set repo_language = null where id = $1", siteProject); err != nil {
		t.Fatal(err)
	}
	if err := e.api.FillRepoLanguages(ctx); err != nil {
		t.Fatal(err)
	}
	languages := map[int64]*string{}
	rows, err := e.pool.Query(ctx, "select id, repo_language from projects where id in ($1, $2, $3)", gameProject, siteProject, oldProject)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		var language *string
		if err := rows.Scan(&id, &language); err != nil {
			t.Fatal(err)
		}
		languages[id] = language
	}
	if l := languages[gameProject]; l == nil || *l == "" {
		t.Errorf("the game's language after filling in: %v", l)
	}
	if l := languages[siteProject]; l == nil || *l != "" {
		t.Errorf("the GitLab repo's language after filling in: %v, want ''", l)
	}
	if l := languages[oldProject]; l == nil || *l == "" {
		t.Errorf("the old ship's language after filling in: %v", l)
	}
}
