package api

// Robert (Primary Reviews), Hack Club's Fraud Squad on Telescreen. With it on
// (API.Robert), every approved ship goes to the fraud check, and every ship
// at the fraud check is sent to Robert, where the Fraud Squad scores it from
// 1 to 10:
//
//	5 or more  it passes: on to HQ sign-off, with the hours the Fraud Squad
//	           said to cut (their "deflateHours" review field) taken off
//	4 or less  a hard reject, held at reject_check for HQ or an admin to
//	           uphold, soften or put back in the queue, like any hard reject
//	           from someone without HQ powers (hardrejects.go)
//
// Crossroads' own fraud reviewers are the backup: they can still decide a
// ship at the fraud check, and the first decision wins. One that leaves the
// fraud check before anyone at Robert looked at it is withdrawn from Robert.
// Ships Robert can't take (no Slack ID, no Hackatime projects, no code link)
// stay with them, with a note on the timeline saying why.
//
// Once a ship is decided on Crossroads (signed off, or rejected), Crossroads
// gives Robert the outcome. Robert's decisions are on the timeline as
// Robert's, with no actor: they aren't anyone's review, so they're never paid
// or counted.
//
// How Crossroads hears from Robert: RunRobert reads, every minute, the
// projects the Fraud Squad passed (Robert sends no webhook for those), and
// Robert's webhook (POST /api/robert/webhook) says when it rejects one, or the
// Fraud Squad takes a decision back. Each ship Robert has is also read again
// now and then, in case a webhook went missing.
//
// A decision of Robert's that comes after the ship left the fraud check
// doesn't move it; it goes on the timeline as a note. If the Fraud Squad
// takes back a decision that put the ship where it is (passed to HQ, or held
// as a hard reject), the ship goes back to the fraud check to wait for them.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/robert"
)

const (
	robertName = "Robert (Hack Club Fraud Squad)"
	// What a ship's owner is told when HQ upholds or softens a Robert
	// rejection. The Fraud Squad's justification can hold fraud intel, so it
	// stays with reviewers.
	robertRejectFeedback = "Rejected after a Hack Club Fraud Squad review."
	// How many ships each pass sends or reads, at most.
	robertBatch = 25
	// How often a ship waiting on the Fraud Squad is read again, in case a
	// webhook went missing; and one waiting on Crossroads.
	robertWaitingCheck = 15 * time.Minute
	robertIdleCheck    = time.Hour
	// How many pages of passed projects each pass reads, at most.
	robertPassedPages = 20
)

// RunRobert keeps Crossroads and Robert in step, every interval until ctx is
// done.
func (a *API) RunRobert(ctx context.Context, interval time.Duration) {
	for {
		if err := a.SyncRobert(ctx); err != nil {
			log.Printf("robert: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

// SyncRobert sends Robert the ships at the fraud check it doesn't have, acts
// on what it's decided, and tells it what Crossroads decided.
func (a *API) SyncRobert(ctx context.Context) error {
	if a.Robert == nil {
		return nil
	}
	if err := a.Queries.QueueRobertProjects(ctx); err != nil {
		return err
	}
	toSend, err := a.Queries.ListRobertProjectsToSend(ctx, robertBatch)
	if err != nil {
		return err
	}
	for _, id := range toSend {
		if err := a.sendToRobert(ctx, id); err != nil {
			a.robertFailed(ctx, id, "sending it", err)
		}
	}
	if err := a.syncRobertPassed(ctx); err != nil {
		log.Printf("robert: reading the projects the Fraud Squad passed: %v", err)
	}
	due, err := a.Queries.ListRobertProjectsToCheck(ctx, robertBatch)
	if err != nil {
		return err
	}
	for _, row := range due {
		p, err := a.Robert.Project(ctx, row.ProjectID)
		var rerr *robert.Error
		if errors.As(err, &rerr) && rerr.Status == http.StatusNotFound {
			// Gone from Robert: if the ship's at the fraud check, it's sent
			// again.
			err = a.Queries.SetRobertProjectWithdrawn(ctx, db.SetRobertProjectWithdrawnParams{SubmissionID: row.SubmissionID})
		} else if err == nil {
			err = a.syncRobertProject(ctx, row.SubmissionID, p)
		}
		if err != nil {
			a.robertFailed(ctx, row.SubmissionID, "reading it", err)
		}
	}
	return nil
}

func (a *API) robertFailed(ctx context.Context, id int64, doing string, err error) {
	log.Printf("robert: ship %d: %s: %v", id, doing, err)
	if err := a.Queries.SetRobertProjectFailed(ctx, db.SetRobertProjectFailedParams{SubmissionID: id, Error: new(doing + ": " + err.Error())}); err != nil {
		log.Printf("robert: ship %d: %v", id, err)
	}
}

// sendToRobert sends a ship at the fraud check to Robert, or hands it to
// Crossroads' own fraud reviewers if Robert can't take it.
func (a *API) sendToRobert(ctx context.Context, id int64) error {
	row, err := a.Queries.GetSubmissionForReview(ctx, id)
	if err != nil {
		return err
	}
	s, project, owner := row.Submission, row.Project, row.User
	repo := deref(project.RepoUrl)
	switch {
	case owner.SlackID == nil || *owner.SlackID == "":
		return a.handBack(ctx, id, "its maker has no Slack ID, so Robert can't tell who they are")
	case s.Journal:
		return a.handBack(ctx, id, "it claims time from a hardware journal, not Hackatime, so Robert has no time to check")
	case len(s.HackatimeProjects) == 0:
		return a.handBack(ctx, id, "it has no Hackatime projects, so Robert has no time to check")
	case len(s.HackatimeProjects) > 50:
		return a.handBack(ctx, id, "it has more than 50 Hackatime projects, and Robert takes 50 at most")
	case !webURL(repo):
		return a.handBack(ctx, id, "it has no code link, which Robert needs")
	}
	start, _, err := a.windowStart(ctx, project, s)
	if err != nil {
		return err
	}
	np := robert.NewProject{
		Name: project.Name, CodeURL: repo, Submitter: robert.Submitter{SlackID: *owner.SlackID},
		HackatimeProjects: s.HackatimeProjects, Window: robert.Window{Start: start.UTC(), End: s.CountedAt.UTC()},
		ExternalID: strconv.FormatInt(s.ID, 10),
	}
	if demo := deref(project.DemoUrl); webURL(demo) {
		np.DemoURL = demo
	}
	p, err := a.Robert.Submit(ctx, np)
	var rerr *robert.Error
	if errors.As(err, &rerr) && rerr.Status == http.StatusBadRequest {
		return a.handBack(ctx, id, "Robert turned it down ("+rerr.Message+")")
	}
	if err != nil {
		return err
	}
	if err := a.Queries.SetRobertProjectSent(ctx, db.SetRobertProjectSentParams{SubmissionID: id, ProjectID: &p.ID, State: &p.State}); err != nil {
		return err
	}
	// Robert had it already: it was sent before, and has come back to the
	// fraud check. Act on what Robert says of it now.
	if p.State != robert.AwaitingReview {
		full, err := a.Robert.Project(ctx, p.ID)
		if err != nil {
			return err
		}
		return a.syncRobertProject(ctx, id, full)
	}
	return nil
}

// handBack leaves a ship at the fraud check to Crossroads' own fraud
// reviewers, saying why on its timeline.
func (a *API) handBack(ctx context.Context, id int64, why string) error {
	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := a.Queries.WithTx(tx)
	if err := q.SetRobertProjectSkipped(ctx, db.SetRobertProjectSkippedParams{SubmissionID: id, Skipped: &why}); err != nil {
		return err
	}
	if err := addRobertNote(ctx, q, id, db.SubmissionStatusFraudCheck,
		"This ship isn't going to Robert: "+why+". A fraud reviewer here has to check it."); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func addRobertNote(ctx context.Context, q *db.Queries, id int64, stage db.SubmissionStatus, note string) error {
	_, err := q.AddShipEvent(ctx, db.AddShipEventParams{SubmissionID: id, Kind: db.ShipEventKindInternalComment,
		Stage: stage, Internal: &note, Robert: true})
	return err
}

// syncRobertPassed acts on the projects the Fraud Squad has passed, which
// Robert sends no webhook for.
func (a *API) syncRobertPassed(ctx context.Context) error {
	const limit = 100
	for page := range robertPassedPages {
		projects, total, err := a.Robert.List(ctx, robert.AwaitingOutcome, page*limit, limit)
		if err != nil {
			return err
		}
		for _, p := range projects {
			row, err := a.Queries.GetRobertProjectByRobertID(ctx, &p.ID)
			if errors.Is(err, pgx.ErrNoRows) {
				continue // not one of Crossroads'
			}
			if err == nil {
				err = a.syncRobertProject(ctx, row.SubmissionID, p)
			}
			if err != nil {
				a.robertFailed(ctx, row.SubmissionID, "acting on its pass", err)
			}
		}
		if (page+1)*limit >= total || len(projects) == 0 {
			break
		}
	}
	return nil
}

// syncRobertProject brings a ship in line with what Robert says of it (p),
// then tells Robert what Crossroads did with it: withdrawing it if it left
// the fraud check before anyone there looked, or giving the outcome once it's
// decided.
func (a *API) syncRobertProject(ctx context.Context, id int64, p robert.Project) error {
	s, ok, err := a.actOnRobert(ctx, id, p)
	if err != nil || !ok {
		return err
	}
	decided := s.Status == db.SubmissionStatusApproved || s.Status == db.SubmissionStatusRejected
	next, closed := time.Now().Add(robertIdleCheck), false
	switch {
	case p.State == robert.AwaitingReview && p.Review == nil && s.Status != db.SubmissionStatusFraudCheck:
		// It left the fraud check before the Fraud Squad looked: take it back.
		err := a.Robert.Delete(ctx, p.ID, a.decidedBy(ctx, s))
		var rerr *robert.Error
		if errors.As(err, &rerr) && rerr.Status == http.StatusConflict {
			// Someone there has it. Their review goes on the timeline when it
			// comes.
			next = time.Now().Add(robertWaitingCheck)
			break
		}
		if err != nil {
			return err
		}
		return a.Queries.SetRobertProjectWithdrawn(ctx, db.SetRobertProjectWithdrawnParams{SubmissionID: id, Closed: decided})
	case p.State == robert.AwaitingReview:
		next = time.Now().Add(robertWaitingCheck)
	case p.State == robert.AwaitingOutcome && decided:
		status, reason := "approved", ""
		if s.Status == db.SubmissionStatusRejected {
			status, reason = "rejected", strings.TrimSpace(deref(s.Feedback))
			if reason == "" {
				reason = "Rejected on Crossroads."
			}
		}
		err := a.Robert.SetOutcome(ctx, p.ID, status, reason)
		var rerr *robert.Error
		if errors.As(err, &rerr) && rerr.Status == http.StatusConflict {
			// It isn't waiting for one any more. Look again soon.
			next = time.Now()
			break
		}
		if err != nil {
			return err
		}
		if err := a.Queries.SetRobertOutcomeSent(ctx, id); err != nil {
			return err
		}
		closed = true
	case decided && (p.State == robert.Decided || p.State == robert.RejectedFraud):
		closed = true
	}
	return a.Queries.SetRobertProjectChecked(ctx, db.SetRobertProjectCheckedParams{SubmissionID: id, CheckAt: next, Closed: closed})
}

// decidedBy is who moved a ship on from the fraud check, for Robert's audit
// log when it's withdrawn.
func (a *API) decidedBy(ctx context.Context, s db.Submission) string {
	for _, id := range []*int64{s.FraudReviewerID, s.HqReviewerID, s.ReviewerID} {
		if id == nil {
			continue
		}
		if u, err := a.Queries.GetUser(ctx, *id); err == nil {
			return u.Name + " on Crossroads"
		}
	}
	return "Crossroads"
}

// What Crossroads does about what Robert says of a ship.
const (
	robertNothing = ""
	robertPass    = "pass"     // move it from the fraud check to HQ
	robertReject  = "reject"   // hold it at reject_check
	robertNote    = "note"     // a decision that came too late to move it: a note
	robertCleared = "cleared"  // the Fraud Squad took its decision back
	robertHandOff = "hand_off" // nothing new from Robert: to our fraud reviewers
)

// robertVerdict is the decision Robert's project stands for, and when it
// was made: pass or reject, or nothing yet. ours is whether the project's
// outcome is the one Crossroads gave it, rather than a decision of Robert's.
func robertVerdict(p robert.Project, ours bool) (string, *time.Time) {
	at := func() *time.Time {
		if p.Review != nil {
			return &p.Review.At
		}
		if p.Outcome != nil {
			return &p.Outcome.At
		}
		return nil
	}
	switch {
	case p.State == robert.AwaitingOutcome:
		return robertPass, at()
	case p.State == robert.RejectedFraud:
		return robertReject, at()
	case p.State == robert.Decided && !ours && p.Outcome != nil && p.Outcome.Status == "approved":
		// Approved straight away, as in December's trial, or by hand on
		// Robert.
		return robertPass, at()
	case p.State == robert.Decided && !ours && p.Outcome != nil:
		return robertReject, at()
	}
	return robertNothing, nil
}

// robertAction is what to do about Robert's project p for a ship at status,
// given its row.
func robertAction(row db.RobertProject, status db.SubmissionStatus, p robert.Project) string {
	verdict, at := robertVerdict(p, row.OutcomeSentAt != nil)
	actedOn := row.ActedOn != nil && at != nil && row.ActedOn.Equal(*at)
	switch {
	case verdict != robertNothing && status == db.SubmissionStatusFraudCheck && !actedOn:
		return verdict
	case verdict != robertNothing && status == db.SubmissionStatusFraudCheck && row.Skipped == nil:
		// Back at the fraud check after Crossroads acted on this very review
		// (HQ sent it back, or put a hard reject back in the queue): it's
		// for a fraud reviewer here this time.
		return robertHandOff
	case verdict != robertNothing && !actedOn:
		return robertNote
	case verdict == robertNothing && p.State == robert.AwaitingReview && row.ActedOn != nil:
		return robertCleared
	case p.State == robert.Decided && status == db.SubmissionStatusFraudCheck && row.Skipped == nil:
		// Robert has Crossroads' outcome from before the ship came back.
		return robertHandOff
	}
	return robertNothing
}

// actOnRobert moves the ship, or notes on its timeline, what Robert says of
// it, and saves what Robert says. ok is false if Robert's project isn't the
// ship's any more.
func (a *API) actOnRobert(ctx context.Context, id int64, p robert.Project) (db.Submission, bool, error) {
	row, err := a.Queries.GetSubmissionForReview(ctx, id)
	if err != nil {
		return db.Submission{}, false, err
	}
	rp, err := a.Queries.GetRobertProject(ctx, id)
	if err != nil {
		return db.Submission{}, false, err
	}
	if rp.ProjectID == nil || *rp.ProjectID != p.ID {
		return row.Submission, false, nil
	}
	_, at := robertVerdict(p, rp.OutcomeSentAt != nil)
	unchanged := deref(rp.State) == p.State && timesEqual(rp.ReviewedAt, at)
	if unchanged && robertAction(rp, row.Submission.Status, p) == robertNothing {
		return row.Submission, true, nil // the usual case: nothing new
	}

	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		return db.Submission{}, false, err
	}
	defer tx.Rollback(ctx)
	q := a.Queries.WithTx(tx)
	// Locked in the same order as decide, which a reviewer may be running.
	if _, err := q.LockUser(ctx, row.User.ID); err != nil {
		return db.Submission{}, false, err
	}
	s, err := q.LockSubmission(ctx, id)
	if err != nil {
		return db.Submission{}, false, err
	}
	if rp, err = q.LockRobertProject(ctx, id); err != nil {
		return db.Submission{}, false, err
	}
	if rp.ProjectID == nil || *rp.ProjectID != p.ID {
		return s, false, nil
	}

	verdict, at := robertVerdict(p, rp.OutcomeSentAt != nil)
	save := db.SaveRobertProjectParams{SubmissionID: id, State: &p.State, ReviewedAt: at, ActedOn: rp.ActedOn}
	var note string
	if p.Review != nil {
		save.TrustScore, save.Note = new(int32(p.Review.TrustScore)), p.Review.Note
		if cut := p.Review.DeflateSeconds(); cut > 0 {
			save.DeflateSeconds = &cut
		}
		note = strings.TrimSpace(deref(p.Review.Note))
	} else if p.TrustScore != nil {
		save.TrustScore = new(int32(*p.TrustScore))
	}
	if note == "" && p.Outcome != nil && verdict == robertReject {
		note = strings.TrimSpace(deref(p.Outcome.Reason))
	}
	score := "no trust score"
	if save.TrustScore != nil {
		score = fmt.Sprintf("a trust score of %d/10", *save.TrustScore)
	}
	withNote := func(line string) string {
		if note != "" {
			return line + "\n" + note
		}
		return line
	}

	switch robertAction(rp, s.Status, p) {
	case robertPass:
		if err := robertPassShip(ctx, q, &s, p.Review.DeflateSeconds(), withNote("Passed it with "+score+"."), note); err != nil {
			return s, false, err
		}
		save.ActedOn = at
	case robertReject:
		if err := robertRejectShip(ctx, q, &s, withNote("Rejected it as fraud, with "+score+". HQ or an admin has to check the hard reject.")); err != nil {
			return s, false, err
		}
		save.ActedOn = at
	case robertNote:
		what := map[string]string{robertPass: "passed it", robertReject: "rejected it as fraud"}[verdict]
		if err := addRobertNote(ctx, q, id, s.Status, withNote(fmt.Sprintf(
			"The Fraud Squad %s on Robert, with %s, after it had left the fraud check, so it didn't move it.", what, score))); err != nil {
			return s, false, err
		}
		save.ActedOn = at
	case robertHandOff:
		why := "Robert's Fraud Squad already reviewed it (" + score + "), and Crossroads acted on that"
		if verdict == robertNothing {
			why = "Robert already has its outcome from when it was decided before"
		}
		if err := q.SetRobertProjectSkipped(ctx, db.SetRobertProjectSkippedParams{SubmissionID: id, Skipped: &why}); err != nil {
			return s, false, err
		}
		if err := addRobertNote(ctx, q, id, s.Status, "Back at the fraud check, but "+why+". A fraud reviewer here has to check it this time."); err != nil {
			return s, false, err
		}
	case robertCleared:
		if err := robertUndo(ctx, q, &s); err != nil {
			return s, false, err
		}
		save.ActedOn = nil
	}
	if err := q.SaveRobertProject(ctx, save); err != nil {
		return s, false, err
	}
	return s, true, tx.Commit(ctx)
}

func timesEqual(a, b *time.Time) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && a.Equal(*b))
}

func saveReview(ctx context.Context, q *db.Queries, s db.Submission) error {
	_, err := q.SaveSubmissionReview(ctx, db.SaveSubmissionReviewParams{
		ID: s.ID, Status: s.Status, ApprovedSeconds: s.ApprovedSeconds, Feedback: s.Feedback, InternalNotes: s.InternalNotes,
		ReviewerID: s.ReviewerID, ReviewedAt: s.ReviewedAt, Checks: s.Checks, FraudReasons: s.FraudReasons,
		FraudReviewerID: s.FraudReviewerID, FraudReviewedAt: s.FraudReviewedAt, HqReviewerID: s.HqReviewerID, HqReviewedAt: s.HqReviewedAt,
		OverrideReason: s.OverrideReason, TechnicalFeatures: s.TechnicalFeatures, DeflationReason: s.DeflationReason,
		ReturnedTo: s.ReturnedTo,
	})
	return err
}

// robertPassShip passes a ship at the fraud check for Robert, cutting the
// hours the Fraud Squad said to. It waits for HQ sign-off, as after any fraud
// check.
func robertPassShip(ctx context.Context, q *db.Queries, s *db.Submission, cut int32, internal, note string) error {
	from := *s.ApprovedSeconds
	cut = min(max(cut, 0), from) // a cut never adds hours
	seconds := from - cut
	event := db.AddShipEventParams{SubmissionID: s.ID, Kind: db.ShipEventKindFraudPass, Stage: db.SubmissionStatusFraudCheck,
		Seconds: &seconds, Internal: &internal, Robert: true}
	if seconds < from {
		reason := "Cut by Hack Club's Fraud Squad on Robert."
		if note != "" {
			reason = "Hack Club's Fraud Squad on Robert: " + note
		}
		event.DeflationReason, s.DeflationReason = &reason, &reason
	}
	// No fraud reviewer: the event says when Robert passed it.
	s.ApprovedSeconds = &seconds
	s.FraudReviewerID, s.FraudReviewedAt = nil, nil
	s.Status, s.ReturnedTo = db.SubmissionStatusAwaitingHq, nil
	if err := saveReview(ctx, q, *s); err != nil {
		return err
	}
	_, err := q.AddShipEvent(ctx, event)
	return err
}

// robertRejectShip holds a ship at the fraud check as a hard reject, for HQ
// or an admin to check. Until then its owner sees it as it was.
func robertRejectShip(ctx context.Context, q *db.Queries, s *db.Submission, internal string) error {
	s.FraudReviewerID, s.FraudReviewedAt = nil, nil
	s.Status, s.ReturnedTo = db.SubmissionStatusRejectCheck, nil
	if err := saveReview(ctx, q, *s); err != nil {
		return err
	}
	event, err := q.AddShipEvent(ctx, db.AddShipEventParams{SubmissionID: s.ID, Kind: db.ShipEventKindRejection,
		Stage: db.SubmissionStatusFraudCheck, Message: new(robertRejectFeedback), Internal: &internal,
		BlocksResubmit: true, Robert: true})
	if err != nil {
		return err
	}
	return q.AddHardRejectCheck(ctx, db.AddHardRejectCheckParams{ShipEventID: event.ID, SubmissionID: s.ID, Held: true})
}

// robertUndo deals with the Fraud Squad taking back a decision. If it's what
// put the ship where it is, the ship goes back to the fraud check to wait for
// them; otherwise it's a note.
func robertUndo(ctx context.Context, q *db.Queries, s *db.Submission) error {
	switch s.Status {
	case db.SubmissionStatusRejectCheck:
		check, err := q.LockWaitingHardReject(ctx, s.ID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			event, err := q.GetShipEvent(ctx, check.ShipEventID)
			if err != nil {
				return err
			}
			if event.Robert {
				s.Status = db.SubmissionStatusFraudCheck
				if err := saveReview(ctx, q, *s); err != nil {
					return err
				}
				line := "The Fraud Squad took back its rejection on Robert."
				if err := q.SetHardRejectVerdict(ctx, db.SetHardRejectVerdictParams{ShipEventID: event.ID,
					Verdict: new(verdictRequeued), Note: &line}); err != nil {
					return err
				}
				_, err = q.AddShipEvent(ctx, db.AddShipEventParams{SubmissionID: s.ID, Kind: db.ShipEventKindReopened,
					Stage: db.SubmissionStatusRejectCheck, Robert: true,
					Internal: new(line + " It's back at the fraud check, waiting on them.")})
				return err
			}
		}
	case db.SubmissionStatusAwaitingHq:
		pass, err := q.LatestShipEventOfKind(ctx, db.LatestShipEventOfKindParams{SubmissionID: s.ID, Kind: db.ShipEventKindFraudPass})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		approval, err2 := q.LatestShipEventOfKind(ctx, db.LatestShipEventOfKindParams{SubmissionID: s.ID, Kind: db.ShipEventKindApproval})
		if err2 != nil && !errors.Is(err2, pgx.ErrNoRows) {
			return err2
		}
		// Robert's pass is the ship's latest: back to the hours the reviewer
		// approved.
		if err == nil && err2 == nil && pass.Robert && pass.ID > approval.ID && approval.Seconds != nil {
			s.Status, s.ApprovedSeconds, s.DeflationReason = db.SubmissionStatusFraudCheck, approval.Seconds, approval.DeflationReason
			if err := saveReview(ctx, q, *s); err != nil {
				return err
			}
			return addRobertNote(ctx, q, s.ID, db.SubmissionStatusAwaitingHq,
				"The Fraud Squad took back its pass on Robert. It's back at the fraud check, waiting on them.")
		}
	}
	return addRobertNote(ctx, q, s.ID, s.Status, "The Fraud Squad took back its decision on Robert, and is reviewing it again.")
}

// robertWebhook is POST /api/robert/webhook: Robert saying it decided
// something about a project (outcome.set), or the Fraud Squad took a decision
// back (outcome.cleared). It's signed with the event's webhook secret. The
// project is read from Robert on the next pass of RunRobert, so a webhook
// only says when to look; what it says isn't trusted further than that.
func (a *API) robertWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "couldn't read the body", http.StatusBadRequest)
		return
	}
	if !robert.VerifyWebhook(a.RobertWebhookSecret, r.Header.Get("X-Robert-Timestamp"), r.Header.Get("X-Robert-Signature"), body, time.Now()) {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}
	var payload struct {
		Event     string `json:"event"`
		ProjectID string `json:"projectId"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		http.Error(w, "bad JSON", http.StatusBadRequest)
		return
	}
	if payload.ProjectID != "" && (payload.Event == "outcome.set" || payload.Event == "outcome.cleared") {
		if _, err := a.Queries.CheckRobertProjectNow(r.Context(), &payload.ProjectID); err != nil {
			http.Error(w, "couldn't save it", http.StatusInternalServerError)
			log.Printf("robert webhook: %v", err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// robertJSON is where a ship stands with Robert, for its review page.
type robertJSON struct {
	// Robert's state: awaiting_review, awaiting_outcome, rejected_fraud or
	// decided. Empty when it hasn't been sent (yet).
	State      string     `json:"state"`
	TrustScore *int32     `json:"trust_score"`
	ReviewedAt *time.Time `json:"reviewed_at"`
	// Why it isn't going to Robert: Crossroads' fraud reviewers have it.
	Skipped string `json:"skipped,omitempty"`
	// The last thing that went wrong talking to Robert about it.
	Error string `json:"error,omitempty"`
}

// shipRobert is the ship's robertJSON, or nil if it's never been Robert's.
func (a *API) shipRobert(ctx context.Context, id int64) (*robertJSON, error) {
	rp, err := a.Queries.GetRobertProject(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &robertJSON{State: deref(rp.State), TrustScore: rp.TrustScore, ReviewedAt: rp.ReviewedAt,
		Skipped: deref(rp.Skipped), Error: deref(rp.Error)}, nil
}

// webURL is whether link is an http or https URL with a host.
func webURL(link string) bool {
	u, err := url.Parse(link)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
