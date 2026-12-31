package api_test

// AdvanceOffers runs one scheduler tick. Keep the operations between ticks
// deterministic so a claim race doesn't depend on a particular machine's speed.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
)

func TestOfferRegressionBeforeFirstTick(t *testing.T) {
	e := newEnv(t)
	waiting := e.newStageReviewer(t, "UWAIT", true, false, false)
	other := e.newStageReviewer(t, "UOTHER", true, false, false)
	e.waitFor(t, waiting, "review")
	_, ship := e.shipFor(t, "U1", 2)
	got := e.next(t, other)
	e.mustCall(t, other, http.StatusConflict, "POST", "/api/review/submissions/"+itoa(ship)+"/claim", nil, nil)
	if status, _ := e.decide(t, other, ship, map[string]any{"action": "reject", "feedback": "No demo."}); status != http.StatusConflict {
		t.Fatalf("deciding a reserved submission before the first tick returned %d", status)
	}
	e.advanceOffers(t)
	if got == ship || e.offered(t, waiting) != ship {
		t.Errorf("Next returned %d before the first tick. Expected ship %d to go to the waiting reviewer. Offer history %v", got, ship, e.offerStates(t, ship))
	}
}

func TestOfferRegressionExpiredHandoff(t *testing.T) {
	e := newEnv(t)
	first := e.newStageReviewer(t, "UFIRST", true, false, false)
	second := e.newStageReviewer(t, "USECOND", true, false, false)
	other := e.newStageReviewer(t, "UOTHER", true, false, false)
	e.waitFor(t, first, "review")
	e.waitFor(t, second, "review")
	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	if e.offered(t, first) != ship {
		if e.offered(t, second) != ship {
			t.Fatal("missing first offer")
		}
		second = first
	}
	e.offerRunsOut(t, ship)
	if got := e.next(t, other); got != 0 {
		t.Fatalf("Next gave a reserved ship to a third reviewer: %d", got)
	}
	status := e.call(t, other, "POST", "/api/review/submissions/"+itoa(ship)+"/claim", nil, nil)
	e.advanceOffers(t)
	if status != http.StatusConflict || e.offered(t, second) != ship {
		t.Errorf("a third reviewer got HTTP %d from Claim between expiry and handoff. Expected the second reviewer to receive the offer. Offer history %v", status, e.offerStates(t, ship))
	}
}

func TestOfferRegressionPermissionRevoked(t *testing.T) {
	e := newEnv(t)
	r := e.newStageReviewer(t, "UREV", true, true, false)
	e.waitFor(t, r, "review")
	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	offer := e.notify(t, r).Offer
	if offer == nil {
		t.Fatal("missing first offer")
	}
	if _, err := e.pool.Exec(context.Background(), "update users set can_review=false where id=$1", r.ID); err != nil {
		t.Fatal(err)
	}
	// Even a request authenticated just before the change must fail.
	e.mustCall(t, r, http.StatusForbidden, "POST", "/api/review/offers/"+itoa(offer.ID)+"/accept", nil, nil)
	r.CanReview = false
	e.mustCall(t, r, http.StatusForbidden, "POST", "/api/review/submissions/"+itoa(ship)+"/claim", nil, nil)
	status := e.call(t, r, "POST", "/api/review/offers/"+itoa(offer.ID)+"/accept", nil, nil)
	var held bool
	if err := e.pool.QueryRow(context.Background(), "select coalesce(claimed_by=$1 and claim_expires_at > now()+interval '29 minutes',false) from submissions where id=$2", r.ID, ship).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusForbidden || held {
		t.Errorf("after permission was revoked, Claim returned 403 but Accept returned %d. Holds a 30-minute claim: %t", status, held)
	}
}

func TestOfferRegressionAlreadyReviewing(t *testing.T) {
	e := newEnv(t)
	r := e.newStageReviewer(t, "UREV", true, false, false)
	e.waitFor(t, r, "review")
	_, first := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	offer := e.notify(t, r).Offer
	if offer == nil {
		t.Fatal("missing first offer")
	}
	e.mustCall(t, r, http.StatusOK, "POST", "/api/review/offers/"+itoa(offer.ID)+"/accept", nil, nil)
	// The queue tab navigates to the accepted ship. No further heartbeat.
	_, second := e.shipFor(t, "U2", 2)
	e.advanceOffers(t)
	if states := e.offerStates(t, second); len(states) != 0 || e.stillOffering(t, second) {
		t.Errorf("after accepting ship %d and leaving the queue, the same reviewer got ship %d before any new heartbeat", first, second)
	}
}

func TestOfferRegressionPassAfterDirectClaim(t *testing.T) {
	e := newEnv(t)
	r := e.newStageReviewer(t, "UREV", true, false, false)
	e.waitFor(t, r, "review")
	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	offer := e.notify(t, r).Offer
	if offer == nil {
		t.Fatal("missing first offer")
	}
	e.mustCall(t, r, http.StatusOK, "POST", "/api/review/submissions/"+itoa(ship)+"/claim", nil, nil)
	if e.stillOffering(t, ship) || e.notify(t, r).Offer != nil {
		t.Fatal("a direct claim left an open offer")
	}
	// The first tab still shows Pass until its next poll.
	status := e.call(t, r, "POST", "/api/review/offers/"+itoa(offer.ID)+"/pass", nil, nil)
	var held bool
	if err := e.pool.QueryRow(context.Background(), "select coalesce(claimed_by=$1 and claim_expires_at > now()+interval '29 minutes',false) from submissions where id=$2", r.ID, ship).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if status != http.StatusConflict || !held {
		t.Errorf("stale Pass returned %d after a direct claim. Claim retained: %t. Offer history %v", status, held, e.offerStates(t, ship))
	}
}

// A second tab can keep the reviewer online for the entire review.
func TestOfferResumesAfterRelease(t *testing.T) {
	e := newEnv(t)
	r := e.newStageReviewer(t, "UREV", true, false, false)
	other := e.newStageReviewer(t, "UOTHER", true, false, false)
	e.waitFor(t, r, "review")
	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	offer := e.notify(t, r).Offer
	if offer == nil {
		t.Fatal("missing first offer")
	}
	e.mustCall(t, r, http.StatusOK, "POST", "/api/review/offers/"+itoa(offer.ID)+"/accept", nil, nil)
	if !e.notify(t, r).Reviewing {
		t.Fatal("missing active review indicator")
	}
	e.waitFor(t, other, "review")
	_, next := e.shipFor(t, "U2", 2)
	e.advanceOffers(t)
	if e.offered(t, other) != next {
		t.Fatal("another waiting reviewer should get the next ship")
	}
	e.mustCall(t, r, http.StatusNoContent, "POST", "/api/review/submissions/"+itoa(ship)+"/skip", nil, nil)
	if e.notify(t, r).Reviewing {
		t.Fatal("still busy after releasing the claim")
	}
	_, last := e.shipFor(t, "U3", 2)
	e.advanceOffers(t)
	if e.offered(t, r) != last {
		t.Fatal("reviewer should be eligible again after release")
	}
}

func TestOfferWithdrawnWhenAlertsDisabled(t *testing.T) {
	e := newEnv(t)
	r := e.newStageReviewer(t, "UREV", true, false, false)
	other := e.newStageReviewer(t, "UOTHER", true, false, false)
	e.waitFor(t, r, "review")
	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	offer := e.notify(t, r).Offer
	if offer == nil {
		t.Fatal("missing first offer")
	}
	e.waitFor(t, other, "review")
	if state := e.waitFor(t, r); state.Offer != nil {
		t.Fatal("old offer visible after disabling alerts")
	}
	e.mustCall(t, r, http.StatusConflict, "POST", "/api/review/offers/"+itoa(offer.ID)+"/accept", nil, nil)
	e.advanceOffers(t)
	if e.offered(t, other) != ship {
		t.Fatal("disabling alerts should release the offer without a miss")
	}
}

func TestConcurrentOfferAnswers(t *testing.T) {
	e := newEnv(t)
	r := e.newStageReviewer(t, "UREV", true, false, false)
	other := e.newStageReviewer(t, "UOTHER", true, false, false)
	e.waitFor(t, r, "review")
	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	offer := e.notify(t, r).Offer
	if offer == nil {
		t.Fatal("missing first offer")
	}
	e.waitFor(t, other, "review")
	path := "/api/review/offers/" + itoa(offer.ID)
	start := make(chan struct{})
	accepted, passed := make(chan int, 1), make(chan int, 1)
	go func() { <-start; accepted <- e.call(t, r, "POST", path+"/accept", nil, nil) }()
	go func() { <-start; passed <- e.call(t, r, "POST", path+"/pass", nil, nil) }()
	close(start)
	a, p := <-accepted, <-passed
	switch {
	case a == http.StatusOK && p == http.StatusConflict:
		if e.stillOffering(t, ship) || e.offered(t, other) != 0 {
			t.Fatal("accepted ship offered again")
		}
	case p == http.StatusNoContent && a == http.StatusConflict:
		if e.offered(t, other) != ship {
			t.Fatal("pass did not hand off to the next reviewer")
		}
	default:
		t.Fatalf("expected exactly one answer to succeed, accept=%d pass=%d", a, p)
	}
}

func TestOfferRequiresReviewerSession(t *testing.T) {
	e := newMCPEnv(t)
	r := e.newStageReviewer(t, "UREV", true, false, false)
	token := e.newToken(t, r, "review:write")
	e.waitFor(t, r, "review")
	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	offer := e.notify(t, r).Offer
	if offer == nil || offer.SubmissionID != ship {
		t.Fatal("missing offer")
	}

	// Both ordinary claim tools remain available, even to the offer's owner.
	if text, failed := e.tool(t, token, "review_claim_next", map[string]any{"stage": "review"}); failed || strings.Contains(text, "submission_id") {
		t.Fatalf("Next should skip the offer: %s", text)
	}
	args := map[string]any{"submission_id": ship}
	for _, tool := range []string{"review_claim_ship", "review_release_claim", "review_skip_ship"} {
		if text, failed := e.tool(t, token, tool, args); !failed || !strings.Contains(text, "Only the reviewer") {
			t.Fatalf("%s on a held ship: %s", tool, text)
		}
	}

	// Approving a proposed decision is separate from taking the offer.
	actionID := e.askApproval(t, token, "review_decide", map[string]any{
		"submission_id": ship, "stage": "pending", "action": "reject", "feedback": "No demo.",
	})
	var decision assistantAction
	e.mustCall(t, r, http.StatusOK, "POST", actionPath(actionID, "/approve"), nil, &decision)
	if decision.ResultStatus == nil || *decision.ResultStatus != http.StatusForbidden {
		t.Fatalf("assistant decision on held ship: %+v", decision)
	}

	// Even if a route is exposed later, the handler must reject token auth.
	path := "/api/review/offers/" + itoa(offer.ID)
	for _, action := range []string{"/accept", "/pass"} {
		req := httptest.NewRequest("POST", path+action, nil)
		ctx := auth.WithToken(auth.WithUser(req.Context(), r), &db.AccessToken{UserID: r.ID})
		rec := httptest.NewRecorder()
		e.env.router.ServeHTTP(rec, req.WithContext(ctx))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("token %s returned %d, want 403", action, rec.Code)
		}
	}
	if got := e.notify(t, r).Offer; got == nil || got.ID != offer.ID {
		t.Fatal("the original offer should still be available")
	}
	e.mustCall(t, r, http.StatusOK, "POST", path+"/accept", nil, nil)
	if text, failed := e.tool(t, token, "review_claim_ship", args); failed {
		t.Fatalf("renewing an ordinary claim after the reviewer accepted: %s", text)
	}
}
