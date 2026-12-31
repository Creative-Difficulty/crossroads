package api

// Telling reviewers about new ships, so nobody has to sit on an empty queue
// waiting for one, and so the next ship doesn't always go to whoever clicks
// first.
//
// A reviewer with nothing to review turns it on from the review page and
// leaves the page open (they're "waiting" while it keeps asking, see
// reviewNotify). A new ship is then offered to one of them at a time,
// whoever has waited longest first: it's claimed in their name for
// offerWindow, their page tells them (and a Slack DM, if they asked for
// one), and they accept it, pass, or let it run out. Then it goes to the
// next, and once everyone waiting has had it, it's in the queue like any
// ship. With nobody waiting that's at once, so nothing is ever held up.
//
// A reviewer who could take a ship from the queue right now isn't waiting,
// and isn't offered anything: the offers are for when the queue has nothing
// for them. Their page tells them about that ship instead (open in
// notifyJSON).
//
// RunOffers moves the offers on. Only ships at the first review go round, in
// the software and hardware queues.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
	"github.com/scherepi/crossroads-backend/slack"
)

const (
	// How long a reviewer has to answer an offer.
	offerWindow = time.Minute
	// Offers in a row a reviewer can let run out before it turns itself off
	// for them: they're probably away, and each miss holds a ship up.
	offerMaxMisses = 2
	// A reviewer is waiting if their page asked this recently. It asks all
	// the time while it's open (notifyPoll), so this is how soon after they
	// close it they stop being offered ships.
	waiterLive = 15 * time.Second
	// The longest GET /review/notify holds a request open, and how often it
	// looks while it does.
	notifyMaxWait = 25 * time.Second
	notifyPoll    = 2 * time.Second
)

// The queues that can be waited on, by the API's stage names.
var offerStages = []string{"review", "hardware"}

func offerStage(hardware bool) string {
	if hardware {
		return "hardware"
	}
	return "review"
}

// RunOffers moves offers on every interval until ctx is done.
func (a *API) RunOffers(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := a.AdvanceOffers(ctx); err != nil && ctx.Err() == nil {
			log.Printf("moving ship offers on: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// offerDM is a Slack DM about an offer, to send once the offer is saved.
type offerDM struct {
	Name    string
	SlackID *string
	Text    string
}

// AdvanceOffers looks at every ship that's still going round: one whose
// offer ran out or was turned down goes to the next reviewer waiting, and
// one with nobody left to offer it to goes to the queue.
func (a *API) AdvanceOffers(ctx context.Context) error {
	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := a.Queries.WithTx(tx)
	if err := q.LockOffers(ctx); err != nil {
		return err
	}
	dms, err := a.advanceOffersLocked(ctx, q)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	for _, dm := range dms {
		a.sendOfferDM(ctx, dm)
	}
	return nil
}

// Both a pass and a scheduled tick move offers forward under the same lock.
// Slack messages must be sent only after the holds commit.
func (a *API) advanceOffersLocked(ctx context.Context, q *db.Queries) ([]offerDM, error) {
	rows, err := q.ListOfferingSubmissions(ctx)
	if err != nil {
		return nil, err
	}
	var dms []offerDM
	for _, row := range rows {
		dm, err := a.advanceOffer(ctx, q, row)
		if err != nil {
			return nil, fmt.Errorf("ship %d: %w", row.ID, err)
		}
		if dm != nil {
			dms = append(dms, *dm)
		}
	}
	return dms, nil
}

func nextWaiter(ctx context.Context, q *db.Queries, id, ownerID int64, hardware bool) (db.NextOfferWaiterRow, error) {
	return q.NextOfferWaiter(ctx, db.NextOfferWaiterParams{
		Stage: offerStage(hardware), LiveSeconds: int32(waiterLive.Seconds()), OwnerID: ownerID, SubmissionID: id,
	})
}

// advanceOffer does what's next for one ship that's going round. It returns
// a DM if it offered the ship to someone who wants one.
func (a *API) advanceOffer(ctx context.Context, q *db.Queries, row db.ListOfferingSubmissionsRow) (*offerDM, error) {
	end := func(state db.ReviewOfferState) error {
		_, err := q.EndOffer(ctx, db.EndOfferParams{ID: *row.OfferID, State: state})
		return err
	}
	// The queue's from here: everyone waiting has had it, or it's been taken.
	done := func() (*offerDM, error) { return nil, q.EndOffering(ctx, row.ID) }

	open := row.OfferID != nil
	if row.Status != db.SubmissionStatusPending || row.ReturnedTo != nil {
		// Decided meanwhile, or sent back to someone to change their review.
		if open {
			if err := end(db.ReviewOfferStateWithdrawn); err != nil {
				return nil, err
			}
		}
		return done()
	}
	if open {
		theirs := row.ClaimedBy != nil && *row.ClaimedBy == *row.OfferUserID
		if theirs && row.StillEligible && !row.OfferExpired {
			return nil, nil
		}
		// A release, permission change or another active claim isn't a miss.
		if theirs && row.StillEligible {
			if err := end(db.ReviewOfferStateMissed); err != nil {
				return nil, err
			}
			if err := q.WaiterMissed(ctx, db.WaiterMissedParams{UserID: *row.OfferUserID, MaxMisses: offerMaxMisses}); err != nil {
				return nil, err
			}
		} else if err := end(db.ReviewOfferStateWithdrawn); err != nil {
			return nil, err
		}
		if theirs {
			if _, err := q.ReleaseClaim(ctx, db.ReleaseClaimParams{ID: row.ID, UserID: row.OfferUserID}); err != nil {
				return nil, err
			}
			row.Claimed = false
		}
	}
	if row.Claimed {
		return done() // someone has it
	}
	waiter, err := nextWaiter(ctx, q, row.ID, row.OwnerID, row.Hardware)
	if errors.Is(err, pgx.ErrNoRows) {
		return done()
	}
	if err != nil {
		return nil, err
	}
	offer, err := q.CreateOffer(ctx, db.CreateOfferParams{SubmissionID: row.ID, UserID: waiter.UserID, Seconds: int32(offerWindow.Seconds())})
	if err != nil {
		return nil, err
	}
	err = errors.Join(
		q.HoldForOffer(ctx, db.HoldForOfferParams{ID: row.ID, UserID: &waiter.UserID, ExpiresAt: &offer.ExpiresAt}),
		q.WaiterOffered(ctx, waiter.UserID),
	)
	if err != nil || !waiter.Dm {
		return nil, err
	}
	return &offerDM{Name: waiter.Name, SlackID: waiter.SlackID, Text: a.offerDMText(row)}, nil
}

// Opening the link only shows the queue. Accepting needs a separate click.
func (a *API) offerDMText(row db.ListOfferingSubmissionsRow) string {
	link := fmt.Sprintf("%s/review?stage=%s", strings.TrimSuffix(a.PublicURL, "/"), offerStage(row.Hardware))
	return fmt.Sprintf(":bell: *<%s|%s>* (%s) is held for you for %s. Choose *Review it* on the review page to claim it before it goes to the next reviewer.",
		link, slackEscape(row.ProjectName), hoursText(int(row.NewSeconds)), offerWindowText())
}

func offerWindowText() string {
	if offerWindow == time.Minute {
		return "minute"
	}
	return strconv.Itoa(int(offerWindow.Seconds())) + " seconds"
}

// sendOfferDM sends one DM about an offer, once: a late one is no use. Like
// every DM, it goes to DMRedirect on any build but the real site.
func (a *API) sendOfferDM(ctx context.Context, dm offerDM) {
	if a.Slack == nil {
		return
	}
	channel, text := a.DMRedirect, dm.Text
	switch {
	case channel != "":
		text = fmt.Sprintf("_To %s (%s), sent here because this isn't the real site:_\n%s", slackEscape(dm.Name), deref(dm.SlackID), text)
	case dm.SlackID == nil:
		return
	default:
		channel = *dm.SlackID
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, _, err := a.Slack.Post(ctx, slack.Message{Channel: channel, Text: text, Username: dmName}); err != nil {
		log.Printf("DMing %s about a ship offered to them: %v", dm.Name, err)
	}
}

type offerJSON struct {
	ID           int64     `json:"id"`
	SubmissionID int64     `json:"submission_id"`
	ProjectName  string    `json:"project_name"`
	Stage        string    `json:"stage"` // review or hardware
	Category     *string   `json:"category"`
	RepoLanguage *string   `json:"repo_language"`
	NewSeconds   int32     `json:"new_seconds"`
	ExpiresAt    time.Time `json:"expires_at"`
	// How long is left to answer, by the server's clock, for the countdown.
	SecondsLeft float64 `json:"seconds_left"`
}

// notifyJSON is where a reviewer stands with being told about new ships.
type notifyJSON struct {
	// The queues they're told about, of review and hardware. None is off.
	Stages []string `json:"stages"`
	DM     bool     `json:"dm"`
	// Whether a DM can reach them: Slack is set up and they have a Slack ID.
	CanDM bool `json:"can_dm"`
	// It turned itself off after they let offers run out.
	Lapsed    bool `json:"lapsed"`
	Reviewing bool `json:"reviewing"`
	// The ship held for them now, if any.
	Offer *offerJSON `json:"offer"`
	// Ships in those queues they could take right now. While there are any
	// they're offered nothing: the queue has something for them.
	Open         int64 `json:"open"`
	OfferSeconds int   `json:"offer_seconds"`
	// Changes when anything above does. Sent back as ?since= to wait for that.
	Token string `json:"token"`
}

// notifyState reads where reviewer stands, and (touch) notes that their page
// is open and asking, which is what makes them someone to offer ships to.
func (a *API) notifyState(ctx context.Context, reviewer *db.User, touch bool) (notifyJSON, error) {
	out := notifyJSON{Stages: []string{}, CanDM: a.Slack != nil && reviewer.SlackID != nil, OfferSeconds: int(offerWindow.Seconds())}
	if touch {
		if err := a.Queries.TouchWaiter(ctx, reviewer.ID); err != nil {
			return out, err
		}
	}
	waiter, err := a.Queries.GetWaiter(ctx, reviewer.ID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return out, err
	default:
		out.Stages, out.DM, out.Lapsed = waiter.Stages, waiter.Dm, waiter.Lapsed
		out.Reviewing = waiter.Reviewing
	}
	offer, err := a.Queries.GetOpenOfferForUser(ctx, reviewer.ID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return out, err
	default:
		out.Offer = &offerJSON{
			ID: offer.ID, SubmissionID: offer.SubmissionID, ProjectName: offer.ProjectName, Stage: offerStage(offer.Hardware),
			Category: offer.Category, RepoLanguage: nonEmpty(deref(offer.RepoLanguage)), NewSeconds: offer.NewSeconds,
			ExpiresAt: offer.ExpiresAt, SecondsLeft: offer.SecondsLeft,
		}
	}
	if len(out.Stages) > 0 {
		if out.Open, err = a.Queries.CountOpenShipsFor(ctx, db.CountOpenShipsForParams{UserID: reviewer.ID, Stages: out.Stages}); err != nil {
			return out, err
		}
	}
	offerID := int64(0)
	if out.Offer != nil {
		offerID = out.Offer.ID
	}
	out.Token = fmt.Sprintf("%s.%t.%t.%t.%d.%d", strings.Join(out.Stages, "+"), out.DM, out.Lapsed, out.Reviewing, offerID, out.Open)
	return out, nil
}

// reviewNotify is GET /review/notify: where the reviewer stands with being
// told about new ships (notifyJSON).
//
// With ?wait=25&since={token}, it answers once something has changed since
// the answer that came with that token, or after that many seconds (25 at
// most) with the same answer. The review page asks like that over and over
// while it's on: a request held open hears of an offer right away, and
// doesn't rely on timers, which browsers slow down in windows nobody is
// looking at. Asking is also what says the reviewer is there to be offered
// ships; it stops counting waiterLive after the last answer.
func (a *API) reviewNotify(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	reviewer := auth.User(r.Context())
	query := r.URL.Query()
	since := query.Get("since")
	seconds, _ := strconv.Atoi(query.Get("wait"))
	deadline := time.Now().Add(min(max(time.Duration(seconds)*time.Second, 0), notifyMaxWait))
	for {
		state, err := a.notifyState(r.Context(), reviewer, true)
		if err != nil {
			if r.Context().Err() == nil {
				respond.ServerError(w, r, err)
			}
			return
		}
		left := time.Until(deadline)
		if since == "" || state.Token != since || len(state.Stages) == 0 || left <= 0 {
			respond.JSON(w, http.StatusOK, state)
			return
		}
		select {
		case <-r.Context().Done():
			return // they closed the page
		case <-time.After(min(left, notifyPoll)):
		}
	}
}

// setReviewNotify is PUT /review/notify {"stages": ["review"], "dm": false}:
// turns being told about new ships on for those queues (review, hardware),
// or off with none. Each queue is only for people who can decide its first
// reviews.
func (a *API) setReviewNotify(w http.ResponseWriter, r *http.Request) {
	reviewer := auth.User(r.Context())
	var body struct {
		Stages []string `json:"stages"`
		DM     bool     `json:"dm"`
	}
	if !decode(w, r, &body) {
		return
	}
	slices.Sort(body.Stages)
	body.Stages = slices.Compact(body.Stages)
	switch {
	case slices.ContainsFunc(body.Stages, func(s string) bool { return !slices.Contains(offerStages, s) }):
		respond.Error(w, http.StatusUnprocessableEntity, "stages can be any of "+strings.Join(offerStages, ", ")+".")
		return
	case slices.ContainsFunc(body.Stages, func(s string) bool {
		return !permissionsOf(reviewer).canDecide(db.SubmissionStatusPending, s == offerStage(true))
	}):
		respond.Error(w, http.StatusForbidden, "You can't decide ships in that queue, so there's nothing to tell you about.")
		return
	}
	if body.Stages == nil {
		body.Stages = []string{}
	}
	if _, err := a.Queries.SetWaiter(r.Context(), db.SetWaiterParams{UserID: reviewer.ID, Stages: body.Stages, Dm: body.DM}); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	state, err := a.notifyState(r.Context(), reviewer, false)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, state)
}

func (a *API) acceptOffer(w http.ResponseWriter, r *http.Request) {
	a.answerOffer(w, r, true)
}

func (a *API) passOffer(w http.ResponseWriter, r *http.Request) {
	a.answerOffer(w, r, false)
}

func (a *API) answerOffer(w http.ResponseWriter, r *http.Request, accept bool) {
	reviewer := auth.User(r.Context())
	id, ok := idParam(w, r, "offerID")
	if !ok {
		return
	}
	s, err := a.respondToOffer(r.Context(), reviewer, id, accept)
	if err != nil {
		respondProblem(w, r, err)
		return
	}
	if !accept {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	respond.JSON(w, http.StatusOK, struct {
		SubmissionID int64 `json:"submission_id"`
	}{s.ID})
}

const offerSessionMessage = "Only the reviewer can answer an offer on the review page."

// Both the banner and the ordinary claim endpoint go through this check.
// The latter is also available to assistants for unreserved ships.
func (a *API) respondToOffer(ctx context.Context, reviewer *db.User, id int64, accept bool) (db.Submission, error) {
	var s db.Submission
	if auth.Token(ctx) != nil {
		return s, problem(http.StatusForbidden, offerSessionMessage)
	}
	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		return s, err
	}
	defer tx.Rollback(ctx)
	q := a.Queries.WithTx(tx)
	if err := q.LockOffers(ctx); err != nil {
		return s, err
	}
	row, err := q.GetOfferToAnswer(ctx, db.GetOfferToAnswerParams{ID: id, UserID: reviewer.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return s, problem(http.StatusNotFound, "That offer doesn't exist.")
	}
	if err != nil {
		return s, err
	}
	offer := row.ReviewOffer
	gone := problem(http.StatusConflict, "That offer has ended. Check the queue to see if the ship is still available.")
	s, err = q.LockSubmission(ctx, offer.SubmissionID)
	if err != nil {
		return s, err
	}
	if s.Status != db.SubmissionStatusPending || s.ClaimedBy == nil || *s.ClaimedBy != reviewer.ID || s.ClaimExpiresAt == nil {
		return s, gone
	}
	if accept {
		current, err := q.GetUser(ctx, reviewer.ID)
		if err != nil {
			return s, err
		}
		if !permissionsOf(&current).canDecide(s.Status, row.Hardware) || !permissionsOf(reviewer).canDecide(s.Status, row.Hardware) {
			return s, problem(http.StatusForbidden, "You can't decide ships at review.")
		}
		if offer.State == db.ReviewOfferStateAccepted && !s.Offering && s.ClaimExpiresAt.After(time.Now()) {
			return s, nil // another tab accepted, and the claim is still live
		}
	}
	if !row.Answerable || !s.Offering || !s.ClaimExpiresAt.Equal(offer.ExpiresAt) || !offer.ExpiresAt.After(time.Now()) {
		return s, gone
	}
	state := db.ReviewOfferStatePassed
	if accept {
		live, err := q.GetOpenOfferForUser(ctx, reviewer.ID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && live.ID != id) {
			return s, gone
		}
		if err != nil {
			return s, err
		}
		waiter, err := q.GetWaiter(ctx, reviewer.ID)
		if err != nil {
			return s, err
		}
		if waiter.Reviewing {
			return s, problem(http.StatusConflict, "Finish or release your current review first.")
		}
		state = db.ReviewOfferStateAccepted
		if err := q.EndOffering(ctx, s.ID); err != nil {
			return s, err
		}
		s, err = q.ClaimSubmission(ctx, db.ClaimSubmissionParams{UserID: &reviewer.ID, ID: s.ID})
		if err != nil {
			return s, err
		}
	} else {
		if _, err := q.ReleaseClaim(ctx, db.ReleaseClaimParams{ID: s.ID, UserID: &reviewer.ID}); err != nil {
			return s, err
		}
		if err := q.SkipSubmission(ctx, db.SkipSubmissionParams{UserID: reviewer.ID, SubmissionID: s.ID}); err != nil {
			return s, err
		}
	}
	if _, err := q.EndOffer(ctx, db.EndOfferParams{ID: offer.ID, State: state}); err != nil {
		return s, err
	}
	if err := q.WaiterAnswered(ctx, reviewer.ID); err != nil {
		return s, err
	}
	var dms []offerDM
	if !accept {
		dms, err = a.advanceOffersLocked(ctx, q)
		if err != nil {
			return s, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return s, err
	}
	for _, dm := range dms {
		a.sendOfferDM(ctx, dm)
	}
	return s, nil
}
