package api_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/scherepi/crossroads-backend/db"
)

// bonusesNow starts bonuses and the multiplier a minute ago, so reviews made
// now count.
func (e *env) bonusesNow(t *testing.T) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), `update review_settings set bonuses_from = now() - interval '1 minute'`); err != nil {
		t.Fatal(err)
	}
}

// passTrial marks reviewer's trial passed, as if an admin had.
func (e *env) passTrial(t *testing.T, reviewer *db.User) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), `insert into reviewer_pay_profiles (user_id, trial_passed_at) values ($1, now())
		on conflict (user_id) do update set trial_passed_at = now()`, reviewer.ID); err != nil {
		t.Fatal(err)
	}
}

// reviewNow has reviewer decide a new ship, now.
func (e *env) reviewNow(t *testing.T, reviewer *db.User, slackID string, body map[string]any) {
	t.Helper()
	_, id := e.shipFor(t, slackID, 1)
	copied := map[string]any{}
	for k, v := range body {
		copied[k] = v
	}
	if status, result := e.decide(t, reviewer, id, copied); status != http.StatusOK {
		t.Fatalf("reviewing: %d %q", status, result.Error)
	}
}

// leads is each of reviewer's reviews since bonuses started, oldest first:
// whether it earned the multiplier.
func (e *env) leads(t *testing.T, reviewer *db.User) []bool {
	t.Helper()
	rows, err := e.pool.Query(context.Background(), `select p.lead from review_pay p join ship_events e on e.id = p.ship_event_id
		where p.reviewer_id = $1 and e.created_at >= (select bonuses_from from review_settings)
		order by e.created_at, e.id`, reviewer.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []bool
	for rows.Next() {
		var lead bool
		if err := rows.Scan(&lead); err != nil {
			t.Fatal(err)
		}
		out = append(out, lead)
	}
	return out
}

// A review that leaves its reviewer alone in the lead for the week pays
// 1.1x, settled when it's made. A tie isn't a lead, and a soft reject counts
// a quarter. Each day's worth is rounded once.
func TestLeadMultiplier(t *testing.T) {
	e := newEnv(t)
	e.bonusesNow(t)
	ada := e.newStageReviewer(t, "UADA", true, false, false)
	bo := e.newStageReviewer(t, "UBO", true, false, false)
	super := e.newSuperadmin(t)
	// Past their trials (Nov 1, before bonuses), which pay 45 tickets.
	for prefix, r := range map[string]*db.User{"UTA": ada, "UTB": bo} {
		e.trialReviews(t, r, prefix)
		e.mustCall(t, super, http.StatusOK, "POST", "/api/superadmin/reviewer-pay/reviewers/"+itoa(r.ID)+"/trial", nil, nil)
	}

	e.reviewNow(t, ada, "UM1", approve)   // Ada 1, alone: lead
	e.reviewNow(t, bo, "UM2", approve)    // 1 each: a tie
	e.reviewNow(t, bo, "UM3", softReject) // Bo 1¼: lead
	e.reviewNow(t, ada, "UM4", approve)   // Ada 2: lead
	if got := fmt.Sprint(e.leads(t, ada), e.leads(t, bo)); got != "[true true] [false true]" {
		t.Errorf("leads: %s", got)
	}

	// Ada: 4.4 + 4.4 = 8.8, so 9 tickets; 66 + 66 cents. Bo: 4 + 1.1 = 5.1,
	// so 5; 60 + 16.5 = 76.5, so 77.
	a, b := e.compensation(t, ada), e.compensation(t, bo)
	if a.Owed.Tickets != 9 || a.Owed.Cents != 132 || b.Owed.Tickets != 5 || b.Owed.Cents != 77 {
		t.Errorf("owed: Ada %+v, Bo %+v", a.Owed, b.Owed)
	}

	// Paying Ada: what each review was paid adds up to what was paid.
	e.mustCall(t, super, http.StatusCreated, "POST", "/api/superadmin/reviewer-pay/tickets",
		map[string]any{"payments": []map[string]any{{"reviewer_id": ada.ID, "tickets": 9}}}, nil)
	var sum int64
	if err := e.pool.QueryRow(context.Background(), `select coalesce(sum(pe.amount), 0) from review_payment_events pe
		join ship_events e on e.id = pe.ship_event_id where e.actor_id = $1`, ada.ID).Scan(&sum); err != nil {
		t.Fatal(err)
	}
	if got := e.stamps(t, ada); got != 45+9 || sum != 9 {
		t.Errorf("paid Ada %d tickets, her reviews %d", got, sum)
	}

	// A crunch period put in now reprices Bo's unpaid reviews, keeping the
	// multiplier; Ada's paid ones stay as they were.
	e.mustCall(t, super, http.StatusCreated, "POST", "/api/superadmin/crunch-periods", map[string]any{"name": "Rush",
		"starts_at": time.Now().Add(-time.Hour), "ends_at": time.Now().Add(time.Hour), "tickets_per_review": 10, "cents_per_review": 150}, nil)
	if b := e.compensation(t, bo); b.Owed.Tickets != 11 || b.Owed.Cents != 167 {
		t.Errorf("Bo after the crunch: %+v", b.Owed) // 10 + 1.1; 150 + 16.5
	}
	if a := e.compensation(t, ada); a.PaidTickets != 45+9 || a.Owed.Tickets != 0 {
		t.Errorf("Ada after the crunch: %+v", a)
	}
}

type bonuses struct {
	TrialPassed bool `json:"trial_passed"`
	Daily       struct {
		Reviews float64 `json:"reviews"`
		Goal    int     `json:"goal"`
		Earned  bool    `json:"earned"`
		Given   bool    `json:"given"`
	} `json:"daily"`
	Weekly struct {
		Reviews float64 `json:"reviews"`
		Earned  bool    `json:"earned"`
		Given   bool    `json:"given"`
	} `json:"weekly"`
	Leader *struct {
		Name    string  `json:"name"`
		Reviews float64 `json:"reviews"`
	} `json:"leader"`
	Second *struct {
		Name    string  `json:"name"`
		Reviews float64 `json:"reviews"`
	} `json:"second"`
	YouLead     bool    `json:"you_lead"`
	Behind      float64 `json:"behind"`
	LeadReviews int     `json:"lead_reviews"`
}

func (e *env) bonuses(t *testing.T, reviewer *db.User) bonuses {
	t.Helper()
	var b bonuses
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/bonuses", nil, &b)
	return b
}

// The daily shipment is 3 tickets for 3 reviews, the weekly one 8 for 10,
// straight onto the reviewer's balance, once each. They wait for the trial.
func TestReviewShipments(t *testing.T) {
	e := newEnv(t)
	e.bonusesNow(t)
	rue := e.newStageReviewer(t, "URUE", true, false, false)
	new := e.newStageReviewer(t, "UNEW", true, false, false)
	e.passTrial(t, rue)

	e.reviewNow(t, rue, "US1", approve)
	e.reviewNow(t, rue, "US2", approve)
	e.reviewNow(t, rue, "US3", softReject)
	if b := e.bonuses(t, rue); b.Daily.Reviews != 2.25 || b.Daily.Earned || b.Daily.Given || e.stamps(t, rue) != 0 {
		t.Errorf("after 2¼: %+v, %d tickets", b, e.stamps(t, rue))
	}
	e.reviewNow(t, rue, "US4", approve)
	b := e.bonuses(t, rue)
	if !b.Daily.Earned || !b.Daily.Given || b.Weekly.Earned || !b.YouLead || b.LeadReviews != 4 {
		t.Errorf("after 3¼: %+v", b)
	}
	e.bonuses(t, rue) // not twice
	if got := e.stamps(t, rue); got != 3 {
		t.Errorf("after the daily shipment: %d tickets, want 3", got)
	}

	// Not until the trial's passed; then the ones earned come at once.
	for i := range 3 {
		e.reviewNow(t, new, fmt.Sprintf("UN%d", i), approve)
	}
	if b := e.bonuses(t, new); !b.Daily.Earned || b.Daily.Given || b.TrialPassed || e.stamps(t, new) != 0 {
		t.Errorf("before the trial: %+v", b)
	}
	if b := e.bonuses(t, new); b.Leader == nil || b.Leader.Name != rue.Name || b.Behind != 0.5 || b.Second == nil || b.Second.Reviews != 3 {
		t.Errorf("the lead, from behind: %+v", b) // 3¼ - 3 + ¼
	}
	e.passTrial(t, new)
	if err := e.api.GrantReviewBonuses(context.Background(), time.Now(), nil); err != nil {
		t.Fatal(err)
	}
	if got := e.stamps(t, new); got != 3 {
		t.Errorf("after the trial: %d tickets, want 3", got)
	}

	// 10 in the week: 8 more.
	for i := range 7 {
		e.reviewNow(t, rue, fmt.Sprintf("UW%d", i), approve)
	}
	if b := e.bonuses(t, rue); b.Weekly.Reviews != 10.25 || !b.Weekly.Given {
		t.Errorf("after 10¼: %+v", b)
	}
	if got := e.stamps(t, rue); got != 11 {
		t.Errorf("after the weekly shipment: %d tickets, want 11", got)
	}
	var entries int
	if err := e.pool.QueryRow(context.Background(), `select count(*) from stamp_ledger where user_id = $1 and kind = 'review_bonus'`,
		rue.ID).Scan(&entries); err != nil || entries != 2 {
		t.Errorf("review_bonus entries: %d, %v", entries, err)
	}
}
