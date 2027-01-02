package api_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/scherepi/crossroads-backend/db"
)

type notifyState struct {
	Stages    []string `json:"stages"`
	DM        bool     `json:"dm"`
	CanDM     bool     `json:"can_dm"`
	Lapsed    bool     `json:"lapsed"`
	Reviewing bool     `json:"reviewing"`
	Offer     *struct {
		ID           int64   `json:"id"`
		SubmissionID int64   `json:"submission_id"`
		ProjectName  string  `json:"project_name"`
		Stage        string  `json:"stage"`
		NewSeconds   int     `json:"new_seconds"`
		SecondsLeft  float64 `json:"seconds_left"`
	} `json:"offer"`
	Open  int    `json:"open"`
	Token string `json:"token"`
}

// waitFor turns telling reviewer about new ships on, for those queues.
func (e *env) waitFor(t *testing.T, reviewer *db.User, stages ...string) notifyState {
	t.Helper()
	var state notifyState
	e.mustCall(t, reviewer, http.StatusOK, "PUT", "/api/review/notify", map[string]any{"stages": stages}, &state)
	return state
}

// notify is what reviewer's page gets when it asks, which also says they're
// still there.
func (e *env) notify(t *testing.T, reviewer *db.User) notifyState {
	t.Helper()
	var state notifyState
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/notify", nil, &state)
	return state
}

// offered is the ship held for reviewer now, or 0.
func (e *env) offered(t *testing.T, reviewer *db.User) int64 {
	t.Helper()
	if offer := e.notify(t, reviewer).Offer; offer != nil {
		return offer.SubmissionID
	}
	return 0
}

func (e *env) advanceOffers(t *testing.T) {
	t.Helper()
	if err := e.api.AdvanceOffers(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// offerRunsOut makes the offer open on a ship a minute old.
func (e *env) offerRunsOut(t *testing.T, submissionID int64) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, "update review_offers set expires_at = now() - interval '1 second' where submission_id = $1 and state = 'offered'", submissionID); err != nil {
		t.Fatal(err)
	}
	// The claim that holds the ship ends when the offer does.
	if _, err := e.pool.Exec(ctx, `update submissions set claim_expires_at = o.expires_at from review_offers o
		where o.submission_id = submissions.id and o.state = 'offered' and submissions.id = $1`, submissionID); err != nil {
		t.Fatal(err)
	}
}

// waitingFor makes reviewer someone who's been waiting that long.
func (e *env) waitingFor(t *testing.T, reviewer *db.User, d time.Duration) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), "update review_waiters set waiting_since = now() - make_interval(secs => $2) where user_id = $1",
		reviewer.ID, d.Seconds()); err != nil {
		t.Fatal(err)
	}
}

func (e *env) offerStates(t *testing.T, submissionID int64) []string {
	t.Helper()
	offers, err := e.queries.ListOffersForSubmission(context.Background(), submissionID)
	if err != nil {
		t.Fatal(err)
	}
	var states []string
	for _, o := range offers {
		states = append(states, string(o.State))
	}
	return states
}

func (e *env) stillOffering(t *testing.T, submissionID int64) bool {
	t.Helper()
	var offering bool
	if err := e.pool.QueryRow(context.Background(), "select offering from submissions where id = $1", submissionID).Scan(&offering); err != nil {
		t.Fatal(err)
	}
	return offering
}

// next is POST /api/review/next on the review queue: the ship it gave, or 0.
func (e *env) next(t *testing.T, reviewer *db.User) int64 {
	t.Helper()
	var got struct {
		SubmissionID int64 `json:"submission_id"`
	}
	if status := e.call(t, reviewer, "POST", "/api/review/next", map[string]any{"stage": "review"}, &got); status != http.StatusOK && status != http.StatusNoContent {
		t.Fatalf("next: got %d", status)
	}
	return got.SubmissionID
}

// A new ship goes to whoever has waited longest, is theirs alone for a
// minute, then goes to the next, and ends up in the queue.
func TestNewShipGoesRoundTheWaitingReviewers(t *testing.T) {
	e := newEnv(t)
	first := e.newStageReviewer(t, "UFIRST", true, false, false)
	second := e.newStageReviewer(t, "USECOND", true, false, false)
	late := e.newStageReviewer(t, "ULATE", true, false, false)
	e.waitFor(t, second, "review")
	e.waitFor(t, first, "review")
	e.waitingFor(t, first, time.Hour)
	e.waitingFor(t, second, 10*time.Minute)

	_, ship := e.shipFor(t, "U1", 3)
	e.advanceOffers(t)
	state := e.notify(t, first)
	if state.Offer == nil || state.Offer.SubmissionID != ship || state.Offer.ProjectName != "p-U1" || state.Offer.Stage != "review" ||
		state.Offer.NewSeconds != 3*3600 || state.Offer.SecondsLeft <= 50 || state.Offer.SecondsLeft > 60 {
		t.Fatalf("whoever waited longest wasn't offered the ship: %+v", state.Offer)
	}
	if got := e.offered(t, second); got != 0 {
		t.Errorf("the ship was offered to two reviewers at once")
	}

	// It's held for them: the queue says so, and nobody else gets it.
	var queue struct {
		Items []struct {
			ID    int64 `json:"id"`
			Claim *struct {
				UserID  int64 `json:"user_id"`
				Offered bool  `json:"offered"`
			} `json:"claim"`
		} `json:"items"`
	}
	e.mustCall(t, second, http.StatusOK, "GET", "/api/review/queue?stage=review", nil, &queue)
	if len(queue.Items) != 1 || queue.Items[0].Claim == nil || queue.Items[0].Claim.UserID != first.ID || !queue.Items[0].Claim.Offered {
		t.Errorf("the queue while it's offered: %+v", queue.Items)
	}
	if got := e.next(t, late); got != 0 {
		t.Errorf("Next gave someone else a ship that was held")
	}
	if status := e.call(t, late, "POST", "/api/review/submissions/"+itoa(ship)+"/claim", nil, nil); status != http.StatusConflict {
		t.Errorf("claiming a ship that was held: got %d, want 409", status)
	}

	// Nothing moves while they still have time.
	e.advanceOffers(t)
	if got := e.offered(t, second); got != 0 {
		t.Errorf("the ship moved on before the minute was up")
	}

	e.offerRunsOut(t, ship)
	e.advanceOffers(t)
	if got := e.offered(t, second); got != ship {
		t.Fatalf("after the first let it run out, the second was offered %d, want %d", got, ship)
	}
	if got := e.offered(t, first); got != 0 {
		t.Errorf("the first still has an offer after it ran out")
	}

	// Everyone waiting has had it: it's the queue's, for anyone.
	e.offerRunsOut(t, ship)
	e.advanceOffers(t)
	if got, want := e.offerStates(t, ship), []string{"missed", "missed"}; !slices.Equal(got, want) {
		t.Errorf("offers: %v, want %v", got, want)
	}
	if e.stillOffering(t, ship) {
		t.Error("the ship is still going round with nobody left to offer it to")
	}
	if state := e.notify(t, first); state.Open != 1 || state.Offer != nil {
		t.Errorf("someone who missed it, once it's in the queue: %+v", state)
	}
	if got := e.next(t, late); got != ship {
		t.Errorf("Next gave %d once the ship was in the queue, want %d", got, ship)
	}
}

func TestAcceptingAnOfferClaimsTheShip(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	other := e.newStageReviewer(t, "UOTHER", true, false, false)
	e.waitFor(t, reviewer, "review")
	e.waitFor(t, other, "review")
	e.waitingFor(t, reviewer, time.Hour)
	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	offer := e.notify(t, reviewer).Offer
	if offer == nil {
		t.Fatal("no offer")
	}
	path := "/api/review/offers/" + itoa(offer.ID)

	if status := e.call(t, other, "POST", path+"/accept", nil, nil); status != http.StatusNotFound {
		t.Errorf("accepting someone else's offer: got %d, want 404", status)
	}
	var got struct {
		SubmissionID int64 `json:"submission_id"`
	}
	e.mustCall(t, reviewer, http.StatusOK, "POST", path+"/accept", nil, &got)
	if got.SubmissionID != ship {
		t.Errorf("accepted ship %d, want %d", got.SubmissionID, ship)
	}
	var claimedFor float64
	if err := e.pool.QueryRow(context.Background(),
		"select extract(epoch from claim_expires_at - now())::float8 from submissions where id = $1 and claimed_by = $2", ship, reviewer.ID).Scan(&claimedFor); err != nil {
		t.Fatal(err)
	}
	if claimedFor < 29*60 {
		t.Errorf("claimed for %.0fs after accepting, want 30 minutes", claimedFor)
	}
	if e.stillOffering(t, ship) || e.notify(t, reviewer).Offer != nil {
		t.Error("the offer is still open after accepting")
	}
	// The DM's link and the page can both accept: the second is fine.
	e.mustCall(t, reviewer, http.StatusOK, "POST", path+"/accept", nil, &got)
	if status := e.call(t, reviewer, "POST", path+"/pass", nil, nil); status != http.StatusConflict {
		t.Errorf("passing an accepted offer: got %d, want 409", status)
	}
	// It never goes to anyone else.
	e.advanceOffers(t)
	if got := e.offered(t, other); got != 0 {
		t.Error("an accepted ship was offered again")
	}
	if got, want := e.offerStates(t, ship), []string{"accepted"}; !slices.Equal(got, want) {
		t.Errorf("offers: %v, want %v", got, want)
	}
}

// Passing sends it to the next reviewer at once, and counts as a skip.
func TestPassingAnOffer(t *testing.T) {
	e := newEnv(t)
	first := e.newStageReviewer(t, "UFIRST", true, false, false)
	second := e.newStageReviewer(t, "USECOND", true, false, false)
	e.waitFor(t, first, "review")
	e.waitFor(t, second, "review")
	e.waitingFor(t, first, time.Hour)
	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)

	offer := e.notify(t, first).Offer
	e.mustCall(t, first, http.StatusNoContent, "POST", "/api/review/offers/"+itoa(offer.ID)+"/pass", nil, nil)
	if got := e.offered(t, second); got != ship {
		t.Fatalf("after a pass the next reviewer was offered %d, want %d", got, ship)
	}
	if status := e.call(t, first, "POST", "/api/review/offers/"+itoa(offer.ID)+"/accept", nil, nil); status != http.StatusConflict {
		t.Errorf("accepting after passing: got %d, want 409", status)
	}

	// Back in the queue, it isn't something for whoever passed.
	e.offerRunsOut(t, ship)
	e.advanceOffers(t)
	if got, want := e.offerStates(t, ship), []string{"passed", "missed"}; !slices.Equal(got, want) {
		t.Errorf("offers: %v, want %v", got, want)
	}
	if state := e.notify(t, first); state.Open != 0 {
		t.Errorf("a ship they passed on counts as one they could take: %+v", state)
	}
	if got := e.next(t, first); got != 0 {
		t.Error("Next handed back a ship they passed on")
	}
	var misses int
	if err := e.pool.QueryRow(context.Background(), "select misses from review_waiters where user_id = $1", first.ID).Scan(&misses); err != nil || misses != 0 {
		t.Errorf("misses after passing: %d, %v", misses, err)
	}
}

// With nobody waiting a ship isn't held up at all.
func TestShipsGoStraightToTheQueueWithNobodyWaiting(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	_, ship := e.shipFor(t, "U1", 2)
	// Even before anything looks at it.
	if got := e.next(t, reviewer); got != ship {
		t.Fatalf("Next gave %d, want the new ship %d", got, ship)
	}
	e.advanceOffers(t)
	if e.stillOffering(t, ship) || len(e.offerStates(t, ship)) != 0 {
		t.Error("a claimed ship was offered")
	}

	_, another := e.shipFor(t, "U2", 2)
	e.advanceOffers(t)
	if e.stillOffering(t, another) || len(e.offerStates(t, another)) != 0 {
		t.Error("a ship was offered with nobody waiting")
	}
}

func TestWhoIsNotOfferedAShip(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	// Its maker, who reviews too.
	maker, _ := e.newStageReviewer(t, "UMAKER", true, false, false), 0
	e.waitFor(t, maker, "review")
	// Someone whose page stopped asking.
	gone := e.newStageReviewer(t, "UGONE", true, false, false)
	e.waitFor(t, gone, "review")
	if _, err := e.pool.Exec(ctx, "update review_waiters set seen_at = now() - interval '1 minute' where user_id = $1", gone.ID); err != nil {
		t.Fatal(err)
	}
	// Someone only waiting on the hardware queue.
	hardware := e.newStageReviewer(t, "UHARDWARE", true, false, false)
	e.waitFor(t, hardware, "hardware")
	// Someone who had first reviews taken away since.
	demoted := e.newStageReviewer(t, "UDEMOTED", true, false, false)
	e.waitFor(t, demoted, "review")
	if _, err := e.pool.Exec(ctx, "update users set can_review = false where id = $1", demoted.ID); err != nil {
		t.Fatal(err)
	}
	// Someone who turned it off again.
	off := e.newStageReviewer(t, "UOFF", true, false, false)
	e.waitFor(t, off, "review")
	e.waitFor(t, off)

	p := e.createProject(t, maker, projectNamed("mine", "ht-mine"))
	ship := e.submitHours(t, maker, "UMAKER", p, "ht-mine", 3600)
	e.advanceOffers(t)
	if states := e.offerStates(t, ship); len(states) != 0 || e.stillOffering(t, ship) {
		t.Errorf("the ship was offered to someone who shouldn't get it: %v", states)
	}

	// A hardware ship does go to whoever waits on hardware.
	body := projectNamed("board", "ht-board")
	body["hardware"] = true
	body["journal_mode"] = "hackatime"
	delete(body, "category")
	owner := e.newUser(t, "UOWNER")
	board := e.submitHours(t, owner, "UOWNER", e.createProject(t, owner, body), "ht-board", 3600)
	e.advanceOffers(t)
	if state := e.notify(t, hardware); state.Offer == nil || state.Offer.SubmissionID != board || state.Offer.Stage != "hardware" {
		t.Errorf("the hardware ship wasn't offered to the hardware reviewer: %+v", state.Offer)
	}

	// Only people who can decide first reviews can turn it on.
	fraud := e.newStageReviewer(t, "UFRAUD", false, true, false)
	if status := e.call(t, fraud, "PUT", "/api/review/notify", map[string]any{"stages": []string{"review"}}, nil); status != http.StatusForbidden {
		t.Errorf("turning it on without first reviews: got %d, want 403", status)
	}
	if status := e.call(t, maker, "PUT", "/api/review/notify", map[string]any{"stages": []string{"fraud"}}, nil); status != http.StatusUnprocessableEntity {
		t.Errorf("waiting on the fraud queue: got %d, want 422", status)
	}
}

// Someone with a ship in the queue they could take isn't waiting for one.
func TestNoOffersWhileTheQueueHasSomethingForThem(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	_, old := e.shipFor(t, "U1", 2)
	e.advanceOffers(t) // nobody waiting: it's in the queue

	if state := e.waitFor(t, reviewer, "review"); state.Open != 1 {
		t.Fatalf("open with one ship in the queue: %+v", state)
	}
	_, ship := e.shipFor(t, "U2", 2)
	e.advanceOffers(t)
	if states := e.offerStates(t, ship); len(states) != 0 || e.stillOffering(t, ship) {
		t.Errorf("a ship was offered to a reviewer with one waiting in the queue: %v", states)
	}
	if state := e.notify(t, reviewer); state.Open != 2 {
		t.Errorf("open with two ships in the queue: %+v", state)
	}

	// Once they've skipped what's there, they're waiting again.
	for _, id := range []int64{old, ship} {
		e.mustCall(t, reviewer, http.StatusNoContent, "POST", "/api/review/submissions/"+itoa(id)+"/skip", nil, nil)
	}
	_, third := e.shipFor(t, "U3", 2)
	e.advanceOffers(t)
	if got := e.offered(t, reviewer); got != third {
		t.Errorf("offered %d after skipping the queue, want %d", got, third)
	}
}

// Ships that land together go to different reviewers, and the ones left
// over to the queue.
func TestShipsArrivingTogether(t *testing.T) {
	e := newEnv(t)
	first := e.newStageReviewer(t, "UFIRST", true, false, false)
	second := e.newStageReviewer(t, "USECOND", true, false, false)
	e.waitFor(t, first, "review")
	e.waitFor(t, second, "review")
	e.waitingFor(t, first, time.Hour)
	_, a := e.shipFor(t, "U1", 2)
	_, b := e.shipFor(t, "U2", 2)
	_, c := e.shipFor(t, "U3", 2)
	e.advanceOffers(t)
	if got := e.offered(t, first); got != a {
		t.Errorf("the longest waiting was offered %d, want the oldest ship %d", got, a)
	}
	if got := e.offered(t, second); got != b {
		t.Errorf("the second was offered %d, want %d", got, b)
	}
	if e.stillOffering(t, c) || len(e.offerStates(t, c)) != 0 {
		t.Error("the third ship should be in the queue: nobody was left to offer it to")
	}
}

// Letting offers run out twice in a row turns it off.
func TestMissedOffersTurnItOff(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	e.waitFor(t, reviewer, "review")
	for i, slackID := range []string{"U1", "U2"} {
		_, ship := e.shipFor(t, slackID, 2)
		e.advanceOffers(t)
		if got := e.offered(t, reviewer); got != ship {
			t.Fatalf("ship %d: offered %d, want %d", i, got, ship)
		}
		e.offerRunsOut(t, ship)
		e.advanceOffers(t)
		// They've seen it by now, and don't want it.
		e.mustCall(t, reviewer, http.StatusNoContent, "POST", "/api/review/submissions/"+itoa(ship)+"/skip", nil, nil)
	}
	state := e.notify(t, reviewer)
	if len(state.Stages) != 0 || !state.Lapsed {
		t.Fatalf("after two misses: %+v", state)
	}
	_, ship := e.shipFor(t, "U3", 2)
	e.advanceOffers(t)
	if got := e.offered(t, reviewer); got != 0 || e.stillOffering(t, ship) {
		t.Error("a ship was offered after it turned itself off")
	}
	// Turning it back on starts again.
	if state := e.waitFor(t, reviewer, "review"); state.Lapsed || !slices.Equal(state.Stages, []string{"review"}) {
		t.Errorf("after turning it back on: %+v", state)
	}
}

// Claiming an offered ship from its own page is accepting it.
func TestClaimingAnOfferedShipAcceptsIt(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	other := e.newStageReviewer(t, "UOTHER", true, false, false)
	e.waitFor(t, reviewer, "review")
	e.waitFor(t, other, "review")
	e.waitingFor(t, reviewer, time.Hour)
	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	e.mustCall(t, reviewer, http.StatusOK, "POST", "/api/review/submissions/"+itoa(ship)+"/claim", nil, nil)
	if _, err := e.pool.Exec(context.Background(), "update review_offers set expires_at = now() - interval '1 second' where submission_id = $1", ship); err != nil {
		t.Fatal(err)
	}
	e.advanceOffers(t)
	if got, want := e.offerStates(t, ship), []string{"accepted"}; !slices.Equal(got, want) {
		t.Errorf("offers: %v, want %v", got, want)
	}
	if got := e.offered(t, other); got != 0 {
		t.Error("a ship its reviewer claimed went to the next one")
	}
}

// A ship decided while it's offered stops going round.
func TestDecidingAnOfferedShipWithdrawsTheOffer(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	other := e.newStageReviewer(t, "UOTHER", true, false, false)
	e.waitFor(t, reviewer, "review")
	e.waitFor(t, other, "review")
	e.waitingFor(t, reviewer, time.Hour)
	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	offer := e.notify(t, reviewer).Offer
	if status, _ := e.decide(t, reviewer, ship, map[string]any{"action": "reject", "feedback": "No demo."}); status != http.StatusOK {
		t.Fatalf("rejecting a ship offered to them: got %d", status)
	}
	if status := e.call(t, reviewer, "POST", "/api/review/offers/"+itoa(offer.ID)+"/accept", nil, nil); status != http.StatusConflict {
		t.Errorf("accepting a decided ship: got %d, want 409", status)
	}
	e.advanceOffers(t)
	if got, want := e.offerStates(t, ship), []string{"withdrawn"}; !slices.Equal(got, want) {
		t.Errorf("offers: %v, want %v", got, want)
	}
	if e.stillOffering(t, ship) || e.offered(t, other) != 0 {
		t.Error("a decided ship is still going round")
	}
}

func TestOfferDMs(t *testing.T) {
	e := newEnv(t)
	slack := e.withSlack(t)
	wants := e.newStageReviewer(t, "UWANTS", true, false, false)
	quiet := e.newStageReviewer(t, "UQUIET", true, false, false)
	var state notifyState
	e.mustCall(t, wants, http.StatusOK, "PUT", "/api/review/notify", map[string]any{"stages": []string{"review"}, "dm": true}, &state)
	if !state.DM || !state.CanDM {
		t.Fatalf("after asking for DMs: %+v", state)
	}
	e.waitFor(t, quiet, "review")
	e.waitingFor(t, wants, time.Hour)

	_, ship := e.shipFor(t, "U1", 3)
	e.advanceOffers(t)
	posts := slack.called("chat.postMessage")
	if len(posts) != 1 {
		t.Fatalf("posted %d messages, want 1", len(posts))
	}
	text, _ := posts[0].Body["text"].(string)
	link := "<https://crossroads.test/review?stage=review|p-U1>"
	if posts[0].Body["channel"] != "UWANTS" || posts[0].Body["username"] != "Tickets, Please" || !strings.Contains(text, link) || !strings.Contains(text, "3h") {
		t.Errorf("posted %+v, want a DM to UWANTS linking %s", posts[0].Body, link)
	}

	// Nothing for someone who didn't ask.
	e.offerRunsOut(t, ship)
	e.advanceOffers(t)
	if e.offered(t, quiet) != ship {
		t.Fatal("the ship didn't move on")
	}
	if n := len(slack.called("chat.postMessage")); n != 1 {
		t.Errorf("posted %d messages in all, want 1", n)
	}
}

// Asking with a token waits for something to change, and answers the same
// when nothing does.
func TestNotifyWaits(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	state := e.waitFor(t, reviewer, "review")

	began := time.Now()
	var same notifyState
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/notify?wait=1&since="+state.Token, nil, &same)
	if took := time.Since(began); took < 900*time.Millisecond || same.Token != state.Token {
		t.Errorf("with nothing new it answered after %v with token %q, want a second and %q", took, same.Token, state.Token)
	}

	_, ship := e.shipFor(t, "U1", 2)
	e.advanceOffers(t)
	began = time.Now()
	var changed notifyState
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/notify?wait=20&since="+state.Token, nil, &changed)
	if took := time.Since(began); took > 5*time.Second || changed.Offer == nil || changed.Offer.SubmissionID != ship || changed.Token == state.Token {
		t.Errorf("with an offer it answered after %v: %+v", took, changed)
	}
}

// Software and hardware first reviews are separate permissions: a queue's
// ships are only offered to, and its alerts only turned on by, people who can
// decide that queue.
func TestOffersFollowSoftwareAndHardwareReviewers(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	only := func(slackID, column string) *db.User {
		t.Helper()
		reviewer := e.newStageReviewer(t, slackID, true, false, false)
		if _, err := e.pool.Exec(ctx, "update users set "+column+" = false where id = $1", reviewer.ID); err != nil {
			t.Fatal(err)
		}
		return reviewer
	}
	// They waited on both queues, then lost the other kind's first reviews.
	software := e.newStageReviewer(t, "USOFTWARE", true, false, false)
	e.waitFor(t, software, "review", "hardware")
	if _, err := e.pool.Exec(ctx, "update users set can_hardware_review = false where id = $1", software.ID); err != nil {
		t.Fatal(err)
	}
	software.CanHardwareReview = false
	hardware := only("UHARDWAREONLY", "can_review")
	hardware.CanReview = false
	e.waitFor(t, hardware, "hardware")

	for _, tc := range []struct {
		who   *db.User
		stage string
	}{{software, "hardware"}, {hardware, "review"}} {
		if status := e.call(t, tc.who, "PUT", "/api/review/notify", map[string]any{"stages": []string{tc.stage}}, nil); status != http.StatusForbidden {
			t.Errorf("turning on %s alerts without that review: got %d, want 403", tc.stage, status)
		}
	}

	body := projectNamed("board", "ht-board")
	body["hardware"] = true
	body["journal_mode"] = "hackatime"
	delete(body, "category")
	owner := e.newUser(t, "UOWNER")
	board := e.submitHours(t, owner, "UOWNER", e.createProject(t, owner, body), "ht-board", 3600)
	e.advanceOffers(t)
	if state := e.notify(t, software); state.Offer != nil {
		t.Errorf("a hardware ship was offered to a software-only reviewer: %+v", state.Offer)
	}
	if state := e.notify(t, hardware); state.Offer == nil || state.Offer.SubmissionID != board {
		t.Errorf("the hardware ship wasn't offered to the hardware-only reviewer: %+v", state.Offer)
	}
}
