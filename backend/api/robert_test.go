package api_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/scherepi/crossroads-backend/robert"
)

const (
	robertKey    = "ysws_test"
	robertSecret = "whsec_test"
)

// fakeRobert stands in for Robert (Primary Reviews): one event's projects.
type fakeRobert struct {
	mu         sync.Mutex
	projects   map[string]*robert.Project
	byExternal map[string]string
	claimed    map[string]bool
	submitted  []robert.NewProject
	outcomes   map[string]string // project ID → status, as Crossroads gave them
	deleted    []string
	next       int
}

func (f *fakeRobert) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fail := func(status int, message string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": true, "statusCode": status, "message": message})
	}
	if r.Header.Get("Authorization") != "Bearer "+robertKey {
		fail(http.StatusUnauthorized, "Invalid API key")
		return
	}
	rest, _ := strings.CutPrefix(r.URL.Path, "/api/v1/ysws/projects")
	id, action, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
	switch {
	case r.Method == "POST" && id == "":
		var p robert.NewProject
		json.NewDecoder(r.Body).Decode(&p)
		f.submitted = append(f.submitted, p)
		if existing, ok := f.byExternal[p.ExternalID]; ok {
			json.NewEncoder(w).Encode(map[string]any{"id": existing, "state": f.projects[existing].State, "created": false})
			return
		}
		f.next++
		pid := fmt.Sprintf("rp-%d", f.next)
		f.projects[pid] = &robert.Project{ID: pid, ExternalID: &p.ExternalID, State: robert.AwaitingReview}
		f.byExternal[p.ExternalID] = pid
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{"id": pid, "state": robert.AwaitingReview, "created": true})
	case r.Method == "GET" && id == "":
		state := r.URL.Query().Get("state")
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		var all []robert.Project
		for _, pid := range slices.Sorted(func(yield func(string) bool) {
			for k := range f.projects {
				if !yield(k) {
					return
				}
			}
		}) {
			if p := f.projects[pid]; state == "" || p.State == state {
				all = append(all, *p)
			}
		}
		page := all[min(offset, len(all)):min(offset+limit, len(all))]
		json.NewEncoder(w).Encode(map[string]any{"total": len(all), "projects": page})
	case r.Method == "GET":
		p, ok := f.projects[id]
		if !ok {
			fail(http.StatusNotFound, "Project not found")
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"project": p})
	case r.Method == "POST" && action == "outcome":
		p, ok := f.projects[id]
		switch {
		case !ok:
			fail(http.StatusNotFound, "Project not found")
			return
		case p.State != robert.AwaitingOutcome:
			fail(http.StatusConflict, "This submission is not waiting on an outcome")
			return
		}
		var body struct{ Status, Reason string }
		json.NewDecoder(r.Body).Decode(&body)
		if body.Status == "rejected" && body.Reason == "" {
			fail(http.StatusBadRequest, `Reason is required when status is "rejected"`)
			return
		}
		f.outcomes[id] = body.Status
		p.State, p.Outcome = robert.Decided, &robert.Outcome{Status: body.Status, Reason: &body.Reason, At: time.Now()}
		json.NewEncoder(w).Encode(map[string]any{"id": id, "state": p.State, "outcome": p.Outcome})
	case r.Method == "DELETE":
		p, ok := f.projects[id]
		switch {
		case !ok:
			fail(http.StatusNotFound, "Project not found")
			return
		case p.Review != nil || f.claimed[id]:
			fail(http.StatusConflict, "This submission was reviewed or claimed for review and cannot be deleted")
			return
		}
		delete(f.projects, id)
		delete(f.byExternal, *p.ExternalID)
		f.deleted = append(f.deleted, id)
		json.NewEncoder(w).Encode(map[string]any{"id": id, "deleted": true})
	default:
		fail(http.StatusNotFound, "no such route")
	}
}

// review is the Fraud Squad scoring the ship's project.
func (f *fakeRobert) review(t *testing.T, shipID int64, score int, deflateHours float64, note string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	pid, ok := f.byExternal[itoa(shipID)]
	if !ok {
		t.Fatalf("Robert doesn't have ship %d", shipID)
	}
	p := f.projects[pid]
	fields := map[string]any{}
	if deflateHours > 0 {
		fields[robert.DeflateField] = deflateHours
	}
	p.Review = &robert.Review{TrustScore: score, Note: &note, Fields: fields, At: time.Now().Truncate(time.Millisecond)}
	p.TrustScore = &score
	p.State = robert.AwaitingOutcome
	if score <= 4 {
		p.State = robert.RejectedFraud
	}
	return pid
}

// clear is the Fraud Squad taking its review back.
func (f *fakeRobert) clear(shipID int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.projects[f.byExternal[itoa(shipID)]]
	p.Review, p.TrustScore, p.State = nil, nil, robert.AwaitingReview
}

func (f *fakeRobert) state(shipID int64) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	pid, ok := f.byExternal[itoa(shipID)]
	if !ok {
		return ""
	}
	return f.projects[pid].State
}

// withRobert turns Robert on, with its webhook.
func (e *env) withRobert(t *testing.T) *fakeRobert {
	t.Helper()
	fake := &fakeRobert{projects: map[string]*robert.Project{}, byExternal: map[string]string{}, claimed: map[string]bool{}, outcomes: map[string]string{}}
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	e.api.Robert = robert.New(robert.Config{Token: robertKey, BaseURL: server.URL})
	e.api.RobertWebhookSecret = robertSecret
	r := chi.NewRouter()
	r.Mount("/api", e.api.Routes())
	e.router = r
	return fake
}

func (e *env) syncRobert(t *testing.T) {
	t.Helper()
	if err := e.api.SyncRobert(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// robertWebhook sends Robert's webhook about a project, signed with secret.
func (e *env) robertWebhook(t *testing.T, secret, event, projectID string) int {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"event": event, "deliveryId": "d-" + projectID, "eventId": "crossroads", "projectId": projectID})
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	req := httptest.NewRequest("POST", "/api/robert/webhook", bytes.NewReader(body))
	req.Header.Set("X-Robert-Timestamp", ts)
	req.Header.Set("X-Robert-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	return rec.Code
}

func (e *env) shipStatus(t *testing.T, id int64) (status string, approved *int) {
	t.Helper()
	if err := e.pool.QueryRow(context.Background(), "select status, approved_seconds from submissions where id = $1", id).Scan(&status, &approved); err != nil {
		t.Fatal(err)
	}
	return status, approved
}

// robertEvents is the kinds of the ship's events Robert made.
func (e *env) robertEvents(t *testing.T, id int64) []string {
	t.Helper()
	rows, err := e.pool.Query(context.Background(), "select kind::text from ship_events where submission_id = $1 and robert order by id", id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var kinds []string
	for rows.Next() {
		var k string
		rows.Scan(&k)
		kinds = append(kinds, k)
	}
	return kinds
}

func TestRobertPassesAShip(t *testing.T) {
	e := newEnv(t)
	fake := e.withRobert(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	hq := e.newStageReviewer(t, "UHQ", false, false, true)
	_, id := e.shipFor(t, "UMAKER", 5)

	// Nothing's flagged, but with Robert on every ship goes to the fraud check.
	if status, result := e.decide(t, reviewer, id, map[string]any{"action": "approve"}); status != http.StatusOK || result.Submission.Status != "fraud_check" {
		t.Fatalf("approving: %d %q, status %s", status, result.Error, result.Submission.Status)
	}
	if reasons := e.detail(t, hq, id).Submission.FraudReasons; !slices.Contains(reasons, "robert") {
		t.Errorf("fraud reasons %v, want robert among them", reasons)
	}

	e.syncRobert(t)
	if len(fake.submitted) != 1 {
		t.Fatalf("sent Robert %d projects, want 1", len(fake.submitted))
	}
	sent := fake.submitted[0]
	if sent.ExternalID != itoa(id) || sent.Submitter.SlackID != "UMAKER" || !slices.Equal(sent.HackatimeProjects, []string{"ht-UMAKER"}) ||
		sent.CodeURL != "https://github.com/example/p-UMAKER" || sent.Window.End.IsZero() || !sent.Window.Start.Before(sent.Window.End) {
		t.Errorf("sent %+v", sent)
	}
	// Sending again doesn't send it twice.
	e.syncRobert(t)
	if len(fake.submitted) != 1 {
		t.Errorf("sent Robert %d projects after another pass, want still 1", len(fake.submitted))
	}

	// The Fraud Squad passes it, cutting an hour and a half. No webhook comes
	// for a pass: the next pass reads it.
	fake.review(t, id, 7, 1.5, "Some of this is copied from a tutorial.")
	e.syncRobert(t)
	status, approved := e.shipStatus(t, id)
	if status != "awaiting_hq" || approved == nil || *approved != 5*3600-5400 {
		t.Fatalf("after Robert's pass: %s with %v seconds, want awaiting_hq with %d", status, approved, 5*3600-5400)
	}
	if kinds := e.robertEvents(t, id); !slices.Equal(kinds, []string{"fraud_pass"}) {
		t.Errorf("Robert's events: %v, want [fraud_pass]", kinds)
	}
	var detail struct {
		Events []struct {
			Kind     string  `json:"kind"`
			Internal *string `json:"internal"`
			Robert   bool    `json:"robert"`
			Actor    *struct {
				Name string `json:"name"`
			} `json:"actor"`
		} `json:"events"`
		Robert *struct {
			State      string `json:"state"`
			TrustScore *int   `json:"trust_score"`
		} `json:"robert"`
	}
	e.mustCall(t, hq, http.StatusOK, "GET", "/api/review/submissions/"+itoa(id)+"?evidence=0", nil, &detail)
	pass := detail.Events[len(detail.Events)-1]
	if pass.Kind != "fraud_pass" || !pass.Robert || pass.Actor == nil || !strings.Contains(pass.Actor.Name, "Robert") ||
		!strings.Contains(deref(pass.Internal), "7/10") || !strings.Contains(deref(pass.Internal), "copied from a tutorial") {
		t.Errorf("Robert's pass on the timeline: %+v", pass)
	}
	if detail.Robert == nil || detail.Robert.State != robert.AwaitingOutcome || detail.Robert.TrustScore == nil || *detail.Robert.TrustScore != 7 {
		t.Errorf("robert on the review page: %+v", detail.Robert)
	}
	// It's nobody's review: nothing to pay.
	var priced int
	e.pool.QueryRow(context.Background(), "select count(*) from review_pay p join ship_events e on e.id = p.ship_event_id where e.robert").Scan(&priced)
	if priced != 0 {
		t.Errorf("%d of Robert's decisions were priced as reviews", priced)
	}
	// Reading it again changes nothing.
	e.syncRobert(t)
	if kinds := e.robertEvents(t, id); len(kinds) != 1 {
		t.Errorf("Robert's events after another pass: %v", kinds)
	}

	// HQ signs off, and Robert hears.
	if status, result := e.decide(t, hq, id, map[string]any{"action": "approve"}); status != http.StatusOK || result.Submission.Status != "approved" {
		t.Fatalf("signing off: %d %q", status, result.Error)
	}
	e.syncRobert(t)
	if got := fake.outcomes[fake.byExternal[itoa(id)]]; got != "approved" {
		t.Errorf("Robert's outcome: %q, want approved", got)
	}
}

func TestRobertRejectsAShip(t *testing.T) {
	e := newEnv(t)
	fake := e.withRobert(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	hq := e.newStageReviewer(t, "UHQ", false, false, true)
	_, id := e.shipFor(t, "UMAKER", 5)
	e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	e.syncRobert(t)

	// A webhook has to be signed.
	pid := fake.review(t, id, 2, 0, "The heartbeats are a script.")
	if status := e.robertWebhook(t, "whsec_wrong", "outcome.set", pid); status != http.StatusUnauthorized {
		t.Errorf("a badly signed webhook: %d, want 401", status)
	}
	if status := e.robertWebhook(t, robertSecret, "outcome.set", pid); status != http.StatusNoContent {
		t.Fatalf("Robert's webhook: %d, want 204", status)
	}
	e.syncRobert(t)
	// Held for HQ, like any hard reject from someone without HQ powers.
	if status, approved := e.shipStatus(t, id); status != "reject_check" || approved == nil || *approved != 5*3600 {
		t.Fatalf("after Robert's rejection: %s with %v seconds, want reject_check with what it showed", status, approved)
	}
	var held bool
	if err := e.pool.QueryRow(context.Background(),
		"select c.held from hard_reject_checks c join ship_events e on e.id = c.ship_event_id where e.robert and c.submission_id = $1 and c.verdict is null", id,
	).Scan(&held); err != nil || !held {
		t.Fatalf("no held hard reject check for Robert's rejection: %v", err)
	}

	// The Fraud Squad takes it back: back to the fraud check, waiting on them.
	fake.clear(id)
	if status := e.robertWebhook(t, robertSecret, "outcome.cleared", pid); status != http.StatusNoContent {
		t.Fatalf("Robert's webhook: %d", status)
	}
	e.syncRobert(t)
	if status, _ := e.shipStatus(t, id); status != "fraud_check" {
		t.Fatalf("after the Fraud Squad took it back: %s, want fraud_check", status)
	}

	// They reject it again, and HQ upholds it.
	fake.review(t, id, 1, 0, "Still a script.")
	e.robertWebhook(t, robertSecret, "outcome.set", pid)
	e.syncRobert(t)
	e.mustCall(t, hq, http.StatusNoContent, "POST", "/api/review/submissions/"+itoa(id)+"/hard-reject-check", map[string]any{"verdict": "uphold"}, nil)
	if status, _ := e.shipStatus(t, id); status != "rejected" {
		t.Fatalf("after HQ upheld it: %s", status)
	}
	var feedback, blockedBy *string
	e.pool.QueryRow(context.Background(),
		"select s.feedback, p.resubmit_block_reason from submissions s join projects p on p.id = s.project_id where s.id = $1", id).Scan(&feedback, &blockedBy)
	if deref(feedback) != "Rejected after a Hack Club Fraud Squad review." || !strings.Contains(deref(blockedBy), "Still a script.") {
		t.Errorf("rejected with feedback %q, blocked because %q", deref(feedback), deref(blockedBy))
	}
	// A fraud rejection is Robert's outcome already: nothing to send.
	e.syncRobert(t)
	if len(fake.outcomes) != 0 {
		t.Errorf("sent Robert outcomes %v, want none", fake.outcomes)
	}
}

func TestOurFraudReviewerGetsThereFirst(t *testing.T) {
	e := newEnv(t)
	fake := e.withRobert(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	fraud := e.newStageReviewer(t, "UFRAUD", false, true, false)
	_, id := e.shipFor(t, "UMAKER", 5)
	e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	e.syncRobert(t)

	if status, result := e.decide(t, fraud, id, map[string]any{"action": "approve"}); status != http.StatusOK || result.Submission.Status != "awaiting_hq" {
		t.Fatalf("our fraud check: %d %q", status, result.Error)
	}
	// Nobody at Robert had looked: it's withdrawn.
	e.syncRobert(t)
	if len(fake.deleted) != 1 || fake.state(id) != "" {
		t.Fatalf("withdrew %v from Robert, want the ship's project", fake.deleted)
	}

	// Another ship, which someone at Robert has claimed: it stays, and their
	// review is a note when it comes.
	_, id2 := e.shipFor(t, "UMAKER2", 5)
	e.decide(t, reviewer, id2, map[string]any{"action": "approve"})
	e.syncRobert(t)
	fake.mu.Lock()
	fake.claimed[fake.byExternal[itoa(id2)]] = true
	fake.mu.Unlock()
	e.decide(t, fraud, id2, map[string]any{"action": "approve"})
	e.syncRobert(t)
	fake.review(t, id2, 3, 0, "Looks scripted.")
	if _, err := e.pool.Exec(context.Background(), "update robert_projects set check_at = now()"); err != nil {
		t.Fatal(err)
	}
	e.syncRobert(t)
	if status, _ := e.shipStatus(t, id2); status != "awaiting_hq" {
		t.Errorf("Robert's late rejection moved the ship to %s", status)
	}
	if kinds := e.robertEvents(t, id2); !slices.Equal(kinds, []string{"internal_comment"}) {
		t.Errorf("Robert's events: %v, want a note", kinds)
	}
}

func TestRobertCantTakeEveryShip(t *testing.T) {
	e := newEnv(t)
	fake := e.withRobert(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	owner, id := e.shipFor(t, "UMAKER", 5)
	e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	if _, err := e.pool.Exec(context.Background(), "update users set slack_id = null where id = $1", owner.ID); err != nil {
		t.Fatal(err)
	}
	e.syncRobert(t)
	if len(fake.submitted) != 0 {
		t.Errorf("sent Robert a ship whose maker has no Slack ID")
	}
	if kinds := e.robertEvents(t, id); !slices.Equal(kinds, []string{"internal_comment"}) {
		t.Errorf("Robert's events: %v, want a note saying why", kinds)
	}
	e.syncRobert(t)
	if kinds := e.robertEvents(t, id); len(kinds) != 1 {
		t.Errorf("the note again: %v", kinds)
	}
}

func TestRobertIsOffWithoutAKey(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	_, id := e.shipFor(t, "UMAKER", 5)
	if _, result := e.decide(t, reviewer, id, map[string]any{"action": "approve"}); result.Submission.Status != "awaiting_hq" {
		t.Errorf("without Robert an unflagged ship went to %s", result.Submission.Status)
	}
	e.syncRobert(t)
	// And the webhook isn't there.
	if status := e.robertWebhook(t, robertSecret, "outcome.set", "rp-1"); status == http.StatusNoContent {
		t.Errorf("the webhook answered without Robert on")
	}
}
