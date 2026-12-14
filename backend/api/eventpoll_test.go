package api_test

import (
	"context"
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/scherepi/crossroads-backend/api"
	"github.com/scherepi/crossroads-backend/auth"
)

func TestEventPoll(t *testing.T) {
	closes := api.EventPollCloses
	api.EventPollCloses = time.Now().Add(time.Hour)
	t.Cleanup(func() { api.EventPollCloses = closes })
	e := newEnv(t)
	alice := e.newUser(t, "U1")
	bob := e.newUser(t, "U2")
	type poll struct {
		Options []struct {
			ID    string `json:"id"`
			Label string `json:"label"`
			Votes int64  `json:"votes"`
		} `json:"options"`
		Mine   *string `json:"mine"`
		Closed bool    `json:"closed"`
	}
	votes := func(p poll) map[string]int64 {
		m := map[string]int64{}
		for _, o := range p.Options {
			m[o.ID] = o.Votes
		}
		return m
	}

	var got poll
	e.mustCall(t, alice, http.StatusOK, "GET", "/api/event-poll", nil, &got)
	if len(got.Options) != 2 || got.Options[0].Label != "Feb 9th" || got.Mine != nil {
		t.Fatalf("before voting: %+v", got)
	}

	e.mustCall(t, alice, http.StatusOK, "PUT", "/api/event-poll/vote", map[string]string{"choice": "feb-9"}, &got)
	if got.Mine == nil || *got.Mine != "feb-9" || votes(got)["feb-9"] != 1 {
		t.Fatalf("after alice votes: %+v", got)
	}
	e.mustCall(t, bob, http.StatusOK, "PUT", "/api/event-poll/vote", map[string]string{"choice": "feb-16"}, nil)
	// Voting again changes the vote rather than adding one.
	e.mustCall(t, alice, http.StatusOK, "PUT", "/api/event-poll/vote", map[string]string{"choice": "feb-16"}, &got)
	if v := votes(got); v["feb-9"] != 0 || v["feb-16"] != 2 || *got.Mine != "feb-16" {
		t.Fatalf("after alice changes: %+v", got)
	}

	e.mustCall(t, bob, http.StatusUnprocessableEntity, "PUT", "/api/event-poll/vote", map[string]string{"choice": "mar-1"}, nil)
	e.mustCall(t, bob, http.StatusOK, "GET", "/api/event-poll", nil, &got)
	if *got.Mine != "feb-16" {
		t.Fatalf("a bad vote changed bob's: %+v", got)
	}

	// Retracting takes the vote out of the count, leaves bob's, and can be
	// done again harmlessly; then alice can vote afresh.
	e.mustCall(t, alice, http.StatusOK, "DELETE", "/api/event-poll/vote", nil, &got)
	if v := votes(got); got.Mine != nil || v["feb-16"] != 1 {
		t.Fatalf("after alice retracts: %+v", got)
	}
	e.mustCall(t, alice, http.StatusOK, "DELETE", "/api/event-poll/vote", nil, nil)
	e.mustCall(t, alice, http.StatusOK, "PUT", "/api/event-poll/vote", map[string]string{"choice": "feb-9"}, &got)
	if v := votes(got); *got.Mine != "feb-9" || v["feb-9"] != 1 || v["feb-16"] != 1 {
		t.Fatalf("after alice votes again: %+v", got)
	}

	// Once it closes, votes can't be cast, changed or taken back, and the
	// poll says so.
	api.EventPollCloses = time.Now().Add(-time.Minute)
	e.mustCall(t, alice, http.StatusConflict, "PUT", "/api/event-poll/vote", map[string]string{"choice": "feb-16"}, nil)
	e.mustCall(t, alice, http.StatusConflict, "DELETE", "/api/event-poll/vote", nil, nil)
	e.mustCall(t, bob, http.StatusOK, "GET", "/api/event-poll", nil, &got)
	if v := votes(got); !got.Closed || *got.Mine != "feb-16" || v["feb-9"] != 1 || v["feb-16"] != 1 {
		t.Fatalf("after it closes: %+v", got)
	}
}

func TestAdminEventPoll(t *testing.T) {
	e := newEnv(t)
	admin := e.newAdmin(t)
	alice := e.newUser(t, "U1")
	bob := e.newUser(t, "U2")
	e.newUser(t, "U3") // hasn't voted: not in the list
	ctx := context.Background()

	// Alice: 3h logged over two days. Shipped counts her approved ship (1h)
	// and the one in review (2.5h), not the two rejected ones (2h, 0.5h).
	var p1, p2, p3 int64
	for _, id := range []*int64{&p1, &p2, &p3} {
		if err := e.pool.QueryRow(ctx, "insert into projects (user_id, name) values ($1, 'p') returning id", alice.ID).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.pool.Exec(ctx, "insert into project_activity (project_id, day, seconds) values ($1, '2026-11-01', 7200), ($1, '2026-11-02', 3600)", p1); err != nil {
		t.Fatal(err)
	}
	reviewer := e.newReviewer(t)
	ship := func(project int64, status string, seconds int) {
		t.Helper()
		if _, err := e.pool.Exec(ctx, `insert into submissions (project_id, hackatime_projects, status, hackatime_seconds, new_seconds, submitted_at,
			approved_seconds, reviewer_id, reviewed_at, feedback)
			values ($1, '{}', $2::submission_status, $3::integer, $3::integer, now(),
			case when $2::text = 'approved' then $3::integer end,
			case when $2::text <> 'pending' then $4::bigint end,
			case when $2::text <> 'pending' then now() end,
			case when $2::text = 'rejected' then 'no' end)`, project, status, seconds, reviewer.ID); err != nil {
			t.Fatal(err)
		}
	}
	ship(p1, "approved", 3600)
	ship(p2, "rejected", 7200)
	ship(p2, "pending", 9000)
	ship(p3, "rejected", 1800)

	e.mustCall(t, alice, http.StatusOK, "PUT", "/api/event-poll/vote", map[string]string{"choice": "feb-16"}, nil)
	e.mustCall(t, bob, http.StatusOK, "PUT", "/api/event-poll/vote", map[string]string{"choice": "feb-9"}, nil)

	var got struct {
		Options []struct {
			ID    string `json:"id"`
			Votes int64  `json:"votes"`
		} `json:"options"`
		Responses []struct {
			Email          string `json:"email"`
			Label          string `json:"label"`
			LoggedSeconds  int64  `json:"logged_seconds"`
			ShippedSeconds int64  `json:"shipped_seconds"`
		} `json:"responses"`
	}
	e.mustCall(t, admin, http.StatusOK, "GET", "/api/admin/event-poll", nil, &got)
	if len(got.Responses) != 2 || got.Options[0].Votes != 1 || got.Options[1].Votes != 1 {
		t.Fatalf("got %+v", got)
	}
	a := got.Responses[0]
	if a.Email != alice.Email || a.Label != "Feb 16th" || a.LoggedSeconds != 10800 || a.ShippedSeconds != 3600+9000 {
		t.Errorf("alice: %+v", a)
	}
	if b := got.Responses[1]; b.Email != bob.Email || b.LoggedSeconds != 0 || b.ShippedSeconds != 0 {
		t.Errorf("bob: %+v", b)
	}

	// Participants can't see it.
	e.mustCall(t, alice, http.StatusForbidden, "GET", "/api/admin/event-poll", nil, nil)

	// The CSV has the same rows, in hours.
	req := httptest.NewRequest("GET", "/api/admin/event-poll?format=csv", nil)
	req = req.WithContext(auth.WithUser(req.Context(), admin))
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/csv") ||
		!strings.Contains(rec.Header().Get("Content-Disposition"), "crossroads-event-poll-") {
		t.Fatalf("CSV: %d %v", rec.Code, rec.Header())
	}
	records, err := csv.NewReader(rec.Body).ReadAll()
	if err != nil || len(records) != 3 {
		t.Fatalf("CSV: %d rows, %v", len(records), err)
	}
	if strings.Join(records[0], "|") != "Name|Email|Slack ID|Vote|Voted at (Eastern)|Hours logged|Hours shipped" {
		t.Errorf("CSV header: %v", records[0])
	}
	if r := records[1]; r[1] != alice.Email || r[3] != "Feb 16th" || r[5] != "3.00" || r[6] != "3.50" {
		t.Errorf("CSV alice: %v", r)
	}
}
