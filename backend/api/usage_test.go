package api_test

import (
	"context"
	"net/http"
	"testing"
)

// Staff pages record what reviewers use; the admin page reads it back with
// how each person reviewed. Participants can't record anything, and a bad
// event is dropped without losing the rest.
func TestUsage(t *testing.T) {
	e := newEnv(t)
	rita := e.newStageReviewer(t, "URITA", true, false, false)
	admin := e.newAdmin(t)
	maker, ship := e.shipFor(t, "UMAKER", 10)

	events := map[string]any{"events": []map[string]any{
		{"kind": "page", "target": "review.ship", "page": "review/ship", "submission_id": ship},
		{"kind": "link", "target": "demo", "page": "review/ship", "submission_id": ship},
		{"kind": "link", "target": "repo", "page": "review/ship", "submission_id": ship},
		{"kind": "link", "target": "demo", "page": "review/ship", "submission_id": ship},
		{"kind": "view", "target": "tab.github", "page": "review/ship", "submission_id": ship, "ms": 4000},
		{"kind": "edit", "target": "feedback", "page": "review/ship", "submission_id": ship},
		{"kind": "edit", "target": "Free Text!", "page": "review/ship"}, // not a slug: dropped
		{"kind": "typed", "target": "feedback"},                         // not a kind: dropped
	}}
	if status := e.call(t, maker, "POST", "/api/review/usage", events, nil); status != http.StatusForbidden {
		t.Errorf("a participant recorded usage: %d", status)
	}
	e.mustCall(t, rita, http.StatusNoContent, "POST", "/api/review/usage", events, nil)
	// Opened a minute before deciding.
	if _, err := e.pool.Exec(context.Background(), `update usage_events set at = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
	if status, result := e.decide(t, rita, ship, map[string]any{"action": "reject", "feedback": "The demo doesn't load."}); status != http.StatusOK {
		t.Fatalf("deciding: %d %q", status, result.Error)
	}

	var usage struct {
		Targets []struct {
			Kind     string  `json:"kind"`
			Target   string  `json:"target"`
			Uses     int64   `json:"uses"`
			Ships    int64   `json:"ships"`
			MedianMs float64 `json:"median_ms"`
		} `json:"targets"`
		People []struct {
			Name          string  `json:"name"`
			Reviews       int64   `json:"reviews"`
			SoftRejects   int64   `json:"soft_rejects"`
			Links         int64   `json:"links"`
			Edits         int64   `json:"edits"`
			ShipsOpened   int64   `json:"ships_opened"`
			Timed         int64   `json:"timed"`
			MedianSeconds float64 `json:"median_seconds"`
		} `json:"people"`
		Heatmap []struct {
			Reviews int64 `json:"reviews"`
		} `json:"heatmap"`
	}
	if status := e.call(t, rita, "GET", "/api/admin/usage", nil, nil); status != http.StatusForbidden {
		t.Errorf("a reviewer read the usage: %d", status)
	}
	e.mustCall(t, admin, http.StatusOK, "GET", "/api/admin/usage", nil, &usage)
	uses := map[string]int64{}
	for _, u := range usage.Targets {
		uses[u.Kind+":"+u.Target] = u.Uses
		if u.Kind == "view" && u.MedianMs != 4000 {
			t.Errorf("view time: %v", u.MedianMs)
		}
	}
	if len(usage.Targets) != 5 || uses["link:demo"] != 2 || uses["link:repo"] != 1 || uses["edit:feedback"] != 1 {
		t.Errorf("targets: %+v", usage.Targets)
	}
	if len(usage.People) != 1 {
		t.Fatalf("people: %+v", usage.People)
	}
	p := usage.People[0]
	if p.Reviews != 1 || p.SoftRejects != 1 || p.Links != 3 || p.Edits != 1 || p.ShipsOpened != 1 || p.Timed != 1 ||
		p.MedianSeconds < 55 || p.MedianSeconds > 120 {
		t.Errorf("Rita: %+v", p)
	}
	if len(usage.Heatmap) != 1 || usage.Heatmap[0].Reviews != 1 {
		t.Errorf("heatmap: %+v", usage.Heatmap)
	}
}
