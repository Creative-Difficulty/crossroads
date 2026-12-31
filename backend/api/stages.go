package api

// The review stages. A ship (a submission) moves through them like this:
//
//	pending ──approve──▶ fraud_check ──pass──▶ awaiting_hq ──approve──▶ approved
//	   │         │            │                     │
//	   │         └──(HQ, not flagged)───────────────┼──────────────────▶ approved
//	   └──reject──▶ rejected ◀──reject──────────────┘
//	             fraud_check and awaiting_hq can also send it back to pending,
//	             and awaiting_hq can send it back to fraud_check.
//
// A hard reject (decision.BlockResubmit) from someone without HQ powers
// doesn't take effect yet: the ship waits at reject_check, still in review as
// far as its owner can tell, until HQ or an admin upholds it, softens it or
// puts the ship back in the queue (hardrejects.go).
//
// A reviewer's approval goes to the fraud check when the automatic checks
// flag it, when the reviewer asks, when an admin has switched on "every ship
// goes through the fraud check", or when Robert, Hack Club's Fraud Squad, is
// on (robert.go), which checks every ship. Otherwise it waits for HQ, unless the
// reviewer has HQ powers themselves, in which case their approval is the
// sign-off. Stamps, boxes and the Unified YSWS submission all wait for the
// sign-off (finalize).
//
// The in-house review pages (review.go) and Sidekick (sidekick.go) both go
// through decide, so the rules are the same whichever one a reviewer uses.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/projectkind"
)

// Queue names in the API, and the status each one holds.
var stageStatuses = map[string]db.SubmissionStatus{
	"review": db.SubmissionStatusPending,
	"fraud":  db.SubmissionStatusFraudCheck,
	"hq":     db.SubmissionStatusAwaitingHq,
}

func stageName(status db.SubmissionStatus) string {
	for name, s := range stageStatuses {
		if s == status {
			return name
		}
	}
	return ""
}

// inReview is true for a ship at any stage before the end, including a hard
// reject waiting for its check: its owner hasn't been told yet.
func inReview(status db.SubmissionStatus) bool {
	return status == db.SubmissionStatusPending || status == db.SubmissionStatusFraudCheck || status == db.SubmissionStatusAwaitingHq ||
		status == db.SubmissionStatusRejectCheck
}

// claimLength is how long a claim lasts; the queries hard-code it too.
const claimLength = 30 * time.Minute

// permissions are which stages someone can decide. Admins can do all of them.
// The fraud check is two: software ships' (FraudReview) and hardware ships'
// (HardwareFraudReview), which Hack Club's global fraud team doesn't take.
type permissions struct {
	Review              bool `json:"review"`
	FraudReview         bool `json:"fraud_review"`
	HQReview            bool `json:"hq_review"`
	HardwareFraudReview bool `json:"hardware_fraud_review"`
	HardwareReview      bool `json:"hardware_review"`
}

func permissionsOf(u *db.User) permissions {
	if u.Role.IsAdmin() {
		return permissions{true, true, true, true, true}
	}
	if u.Role != db.UserRoleReviewer {
		return permissions{}
	}
	return stagesOf(u)
}

// stagesOf is the stages ticked for someone, whatever their role.
func stagesOf(u *db.User) permissions {
	return permissions{u.CanReview, u.CanFraudReview, u.CanHqReview, u.CanHardwareFraudReview, u.CanHardwareReview}
}

// any is whether p covers any stage at all.
func (p permissions) any() bool {
	return p.Review || p.FraudReview || p.HQReview || p.HardwareFraudReview || p.HardwareReview
}

// canDecide says whether p covers a ship at status, of a hardware project
// or not.
func (p permissions) canDecide(status db.SubmissionStatus, hardware bool) bool {
	switch status {
	case db.SubmissionStatusPending:
		if hardware {
			return p.HardwareReview
		}
		return p.Review
	case db.SubmissionStatusFraudCheck:
		if hardware {
			return p.HardwareFraudReview
		}
		return p.FraudReview
	case db.SubmissionStatusAwaitingHq:
		return p.HQReview
	}
	return false
}

// stageLabel is stageLabels' name for a stage, telling software's first
// review and fraud check from hardware's.
func stageLabel(status db.SubmissionStatus, hardware bool) string {
	switch {
	case hardware && status == db.SubmissionStatusPending:
		return "hardware review"
	case hardware && status == db.SubmissionStatusFraudCheck:
		return "the hardware fraud check"
	}
	return stageLabels[status]
}

var stageLabels = map[db.SubmissionStatus]string{
	db.SubmissionStatusPending:     "review",
	db.SubmissionStatusFraudCheck:  "the fraud check",
	db.SubmissionStatusAwaitingHq:  "HQ sign-off",
	db.SubmissionStatusRejectCheck: "the hard reject check",
}

// reviewError is a problem to show the reviewer as is, with its HTTP status.
type reviewError struct {
	Status  int
	Message string
}

func (e *reviewError) Error() string { return e.Message }

func problem(status int, format string, args ...any) error {
	return &reviewError{status, fmt.Sprintf(format, args...)}
}

// decision is what a reviewer decided about a ship.
type decision struct {
	// approve, reject, send_back or fraud_check. What approving means
	// depends on the stage: deciding the hours, passing the fraud check, or
	// signing off. fraud_check is HQ sending it (back) to the fraud check.
	Action string `json:"action"`
	// Rejections: a hard reject, for fraud. Any reviewer who can decide the
	// stage can do it. The project can't be shipped again until HQ or an
	// admin allows it (PUT
	// /review/projects/{id}/resubmit-block). Without it, a rejection is soft:
	// they change the project and ship it again. Needs internal_notes.
	BlockResubmit bool `json:"block_resubmit"`
	// The status the reviewer saw. If the ship has moved on since, the
	// decision is refused rather than applied to a stage they didn't mean.
	// Optional.
	Stage db.SubmissionStatus `json:"stage"`
	// What the ship claimed when the reviewer saw it (its new_seconds). If
	// its maker has added time since (recount), the decision is refused, so
	// nobody approves or cuts hours they didn't see. Optional.
	NewSeconds *int32 `json:"new_seconds"`
	// Approvals: how much time to accept. Defaults to the reviewer's number
	// (all of new_seconds at the first stage). The fraud check can only cut
	// it; HQ can set anything up to new_seconds.
	ApprovedSeconds *int32 `json:"approved_seconds"`
	Feedback        string `json:"feedback"`       // shown to the participant; required to reject
	InternalNotes   string `json:"internal_notes"` // reviewers only; required to send back
	// HQ's sign-offs and rejections: feedback for the reviewer who approved
	// it, on their review. It goes on the timeline for every reviewer, in
	// their list and in a DM (reviewfeedback.go).
	ReviewerFeedback string `json:"reviewer_feedback"`
	// Send-backs only: to the review queue for anyone to pick up, with a
	// fresh review, rather than to the reviewer who approved it.
	ToQueue bool `json:"to_queue"`
	// First stage only: send it to the fraud check even if nothing's flagged.
	SendToFraud bool `json:"send_to_fraud"`
	// Why approved_seconds is more than Hackatime tracked (new_seconds).
	// Required to approve more than that, at the first stage or HQ; the fraud
	// check can't. An approval over Hackatime always waits for HQ sign-off.
	OverrideReason string `json:"override_reason"`
	// First stage: the specific technical features that account for the
	// hours (required to approve, as on Ari). Reviewers only; it goes into
	// the Unified YSWS justification. HQ can send new ones when signing off.
	TechnicalFeatures string `json:"technical_features"`
	// HQ sign-off only: the first reviewer's justification, as HQ edited it.
	// Left out, it isn't changed; empty clears it. The old text goes on the
	// timeline as a note for reviewers.
	Justification *string `json:"justification"`
	// Why this stage approved fewer hours than came in (the ship's claim at
	// the first stage, the last stage's number after that). Required
	// whenever a stage cuts.
	DeflationReason string `json:"deflation_reason"`
}

type decisionOutcome struct {
	Submission db.Submission
	StampsPaid int64
	// A hard reject takes back every ticket the project earned.
	StampsForfeited int64
	Boxes           []db.Box
	Event           db.ShipEvent // the decision itself
}

// decide applies a decision to a ship at whatever stage it's at. perms are
// what the reviewer may do: their own permissions on the review pages, or
// what Sidekick vouches for.
func (a *API) decide(ctx context.Context, reviewer *db.User, id int64, d decision, perms permissions) (decisionOutcome, error) {
	var out decisionOutcome
	d.Feedback = strings.TrimSpace(d.Feedback)
	d.InternalNotes = strings.TrimSpace(d.InternalNotes)
	d.ReviewerFeedback = strings.TrimSpace(d.ReviewerFeedback)
	d.OverrideReason = strings.TrimSpace(d.OverrideReason)
	d.TechnicalFeatures = strings.TrimSpace(d.TechnicalFeatures)
	d.DeflationReason = strings.TrimSpace(d.DeflationReason)
	if d.Justification != nil {
		d.Justification = new(strings.TrimSpace(*d.Justification))
	}
	switch {
	case d.Action != "approve" && d.Action != "reject" && d.Action != "send_back" && d.Action != "fraud_check":
		return out, problem(http.StatusUnprocessableEntity, `action has to be "approve", "reject", "send_back" or "fraud_check".`)
	case d.Stage != "" && !d.Stage.Valid():
		return out, problem(http.StatusUnprocessableEntity, "stage isn't a status.")
	case d.Action == "reject" && d.Feedback == "":
		return out, problem(http.StatusUnprocessableEntity, "Tell them why it was rejected.")
	case d.BlockResubmit && d.Action != "reject":
		return out, problem(http.StatusUnprocessableEntity, "Only a rejection can stop a project being shipped again.")
	case d.BlockResubmit && d.InternalNotes == "":
		return out, problem(http.StatusUnprocessableEntity, "Say why it's a hard reject, for HQ and the admins.")
	case d.ToQueue && d.Action != "send_back":
		return out, problem(http.StatusUnprocessableEntity, "Only a send-back can go to the review queue.")
	case d.Action == "send_back" && d.InternalNotes == "":
		return out, problem(http.StatusUnprocessableEntity, "Say why you're sending it back, for the reviewer who picks it up.")
	case d.Action == "fraud_check" && d.InternalNotes == "":
		return out, problem(http.StatusUnprocessableEntity, "Say what the fraud check should look at.")
	case d.Action == "fraud_check" && d.Feedback != "":
		return out, problem(http.StatusUnprocessableEntity, "Sending it to the fraud check doesn't tell its owner anything, so leave feedback out.")
	case d.Action != "approve" && d.ApprovedSeconds != nil:
		return out, problem(http.StatusUnprocessableEntity, "Only approvals take approved_seconds.")
	case d.Action != "approve" && d.SendToFraud:
		return out, problem(http.StatusUnprocessableEntity, "Only approvals can be sent to the fraud check.")
	case d.Action != "approve" && d.OverrideReason != "":
		return out, problem(http.StatusUnprocessableEntity, "Only approvals can go over Hackatime's hours.")
	case d.Action != "approve" && (d.TechnicalFeatures != "" || d.DeflationReason != ""):
		return out, problem(http.StatusUnprocessableEntity, "Only approvals take technical features or a deflation reason.")
	case d.Action != "approve" && d.Justification != nil:
		return out, problem(http.StatusUnprocessableEntity, "Only a sign-off can edit the reviewer's justification.")
	case d.ReviewerFeedback != "" && d.Action != "approve" && d.Action != "reject":
		return out, problem(http.StatusUnprocessableEntity, "Sending it on already says why in internal_notes, so leave reviewer_feedback out.")
	case len(d.Feedback) > 5000 || len(d.InternalNotes) > 5000 || len(d.ReviewerFeedback) > 5000 || len(d.OverrideReason) > 5000 ||
		len(d.TechnicalFeatures) > 5000 || len(d.DeflationReason) > 5000 || (d.Justification != nil && len(*d.Justification) > 5000):
		return out, problem(http.StatusUnprocessableEntity, "Keep feedback and notes under 5,000 characters.")
	}

	row, err := a.Queries.GetSubmissionForReview(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, problem(http.StatusNotFound, "That submission doesn't exist.")
	}
	if err != nil {
		return out, err
	}
	// A first-stage approval runs the automatic checks, which ask Hackatime.
	// That's slow, so it happens before taking any locks. If the ship moves on
	// in the meantime, the stage check below refuses the decision.
	var report checkReport
	settings, err := a.Queries.GetReviewSettings(ctx)
	if err != nil {
		return out, err
	}
	if row.Submission.Status == db.SubmissionStatusPending && d.Action == "approve" {
		row.Submission.ApprovedSeconds = d.ApprovedSeconds // how big a JOURNAL.md ship is
		if report, err = a.runChecks(ctx, row, settings); err != nil {
			return out, err
		}
	}

	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer tx.Rollback(ctx)
	q := a.Queries.WithTx(tx)

	owner := row.User
	if owner.ID == reviewer.ID {
		return out, problem(http.StatusForbidden, "You can't review your own project.")
	}
	// Decisions for the same person go one at a time, so each payout sees the
	// running total the last one left.
	if _, err := q.LockUser(ctx, owner.ID); err != nil {
		return out, err
	}
	s, err := q.LockSubmission(ctx, id)
	if err != nil {
		return out, err
	}
	before := s.Status
	switch {
	case !inReview(s.Status):
		return out, problem(http.StatusConflict, "This submission has already been %s.", s.Status)
	case s.Status == db.SubmissionStatusRejectCheck:
		return out, problem(http.StatusConflict, "It's been hard-rejected, and that's waiting for HQ or an admin to check it.")
	case d.Stage != "" && d.Stage != s.Status:
		return out, problem(http.StatusConflict, "Someone else got to this first: it's at %s now. Reload to see what changed.", stageLabels[s.Status])
	case d.NewSeconds != nil && *d.NewSeconds != s.NewSeconds:
		return out, problem(http.StatusConflict, "Its maker added the time they tracked since shipping, so it claims %s now. Reload to see it.", hoursText(int(s.NewSeconds)))
	case !perms.canDecide(s.Status, row.Project.Hardware):
		return out, problem(http.StatusForbidden, "You can't decide ships at %s.", stageLabel(s.Status, row.Project.Hardware))
	}
	if err := checkClaim(ctx, q, s, reviewer); err != nil {
		return out, err
	}

	now := time.Now()
	event := db.AddShipEventParams{SubmissionID: s.ID, ActorID: &reviewer.ID, Stage: s.Status,
		Message: nonEmpty(d.Feedback), Internal: nonEmpty(d.InternalNotes),
		// The reviewer it was sent back to, changing their own review: not a
		// new review, so reviewer pay doesn't pay for it again.
		Redo: s.Status == db.SubmissionStatusPending && s.ReturnedTo != nil && *s.ReturnedTo == reviewer.ID}
	reviewed := s // the review as it came in, which feedback and send-backs are about
	if d.ReviewerFeedback != "" {
		switch {
		case s.Status != db.SubmissionStatusAwaitingHq:
			return out, problem(http.StatusUnprocessableEntity, "Only HQ gives reviewers feedback, when signing off or rejecting.")
		case s.ReviewerID == nil:
			return out, problem(http.StatusUnprocessableEntity, "There's no reviewer on this ship to give feedback to.")
		case *s.ReviewerID == reviewer.ID:
			return out, problem(http.StatusUnprocessableEntity, "It's your own review, so there's nobody to give feedback to.")
		}
		text := "Feedback for the reviewer: " + d.ReviewerFeedback
		if d.InternalNotes != "" {
			text = d.InternalNotes + "\n\n" + text
		}
		event.Internal = &text
	}
	// deflate records why this approval is lower than what came in, and
	// refuses one that doesn't say.
	deflate := func(from, to int32) error {
		if to >= from {
			return nil
		}
		if d.DeflationReason == "" {
			return problem(http.StatusUnprocessableEntity, "Say why you're approving %s instead of %s: it goes to the Unified YSWS DB.", hoursText(int(to)), hoursText(int(from)))
		}
		event.DeflationReason, s.DeflationReason = &d.DeflationReason, &d.DeflationReason
		return nil
	}
	var flagged *db.AddShipEventParams
	var edited *db.AddShipEventParams // HQ's changes to the first review, before its sign-off
	finalize := false
	held := false // a hard reject waiting for its check
	if d.Justification != nil && s.Status != db.SubmissionStatusAwaitingHq {
		return out, problem(http.StatusUnprocessableEntity, "Only HQ can edit the reviewer's justification, when signing off.")
	}

	switch {
	case d.Action == "reject":
		event.Kind = db.ShipEventKindRejection
		s.ReturnedTo = nil
		switch s.Status {
		case db.SubmissionStatusPending:
			s.ReviewerID, s.ReviewedAt = &reviewer.ID, &now
			s.InternalNotes = nonEmpty(d.InternalNotes)
		case db.SubmissionStatusFraudCheck:
			s.FraudReviewerID, s.FraudReviewedAt = &reviewer.ID, &now
		case db.SubmissionStatusAwaitingHq:
			s.HqReviewerID, s.HqReviewedAt = &reviewer.ID, &now
		}
		shownSeconds, shownFeedback := s.ApprovedSeconds, s.Feedback
		s.Status, s.ApprovedSeconds, s.Feedback = db.SubmissionStatusRejected, nil, nonEmpty(d.Feedback)
		switch {
		case d.BlockResubmit && !perms.HQReview:
			// Held for HQ or an admin to check: nothing happens to the
			// project, and its owner isn't told, until then. It keeps the
			// hours and feedback it showed, so to them it looks just as it
			// did; the rejection's feedback waits on the event.
			event.BlocksResubmit, held = true, true
			s.Status, s.ApprovedSeconds, s.Feedback = db.SubmissionStatusRejectCheck, shownSeconds, shownFeedback
		case d.BlockResubmit:
			event.BlocksResubmit = true
			if err := q.BlockResubmit(ctx, db.BlockResubmitParams{ID: s.ProjectID, ResubmitBlockedBy: &reviewer.ID, ResubmitBlockReason: &d.InternalNotes}); err != nil {
				return out, err
			}
			if out.StampsForfeited, err = forfeitStamps(ctx, q, s.ProjectID, &reviewer.ID); err != nil {
				return out, err
			}
		}

	case d.Action == "send_back":
		if s.Status == db.SubmissionStatusPending {
			return out, problem(http.StatusConflict, "It's already waiting for a reviewer.")
		}
		// A send-back is paid as a review, so sending their own back, redoing
		// it and sending it back again would pay one person without end.
		if s.ReviewerID != nil && *s.ReviewerID == reviewer.ID {
			return out, problem(http.StatusForbidden, "It's your own review, so someone else has to send it back.")
		}
		// Back to the reviewer who approved it, to change their review,
		// with what they wrote to start from. The note says what to change.
		// Or, to_queue, back in the queue for anyone, to review afresh: the
		// note is on its timeline.
		event.Kind = db.ShipEventKindSentBack
		was := s
		s = sentBack(s)
		if !d.ToQueue {
			s.ReturnedTo, s.TechnicalFeatures, s.InternalNotes = was.ReviewerID, was.TechnicalFeatures, was.InternalNotes
			if s.Journal {
				s.OverrideReason = was.OverrideReason // how they counted its hours
			}
		}

	case d.Action == "fraud_check":
		// HQ wants another look for fraud before signing off. It keeps the
		// hours and review it has; the fraud check passes, cuts or rejects
		// it as usual, and it comes back to HQ. Who passed it before stays on
		// its timeline: HQ's note on why, under their name, then the flag
		// (which has no actor, like every flag).
		if s.Status != db.SubmissionStatusAwaitingHq {
			return out, problem(http.StatusConflict, "Only HQ can send a ship to the fraud check, while it waits for sign-off.")
		}
		event.Kind = db.ShipEventKindInternalComment
		event.Internal = new("Sent it back to the fraud check: " + d.InternalNotes)
		flagged = &db.AddShipEventParams{SubmissionID: s.ID, Kind: db.ShipEventKindFlagged,
			Stage: db.SubmissionStatusFraudCheck, Internal: new(fraudReasonText([]string{"hq"}, nil))}
		s.Status, s.ReturnedTo = db.SubmissionStatusFraudCheck, nil
		s.FraudReviewerID, s.FraudReviewedAt = nil, nil
		if !slices.Contains(s.FraudReasons, "hq") {
			s.FraudReasons = append(s.FraudReasons, "hq")
		}

	case s.Status == db.SubmissionStatusPending: // approving the hours
		s.ReturnedTo = nil
		seconds := s.NewSeconds
		if d.ApprovedSeconds != nil {
			seconds = *d.ApprovedSeconds
		} else if projectkind.OfShip(s) == projectkind.JournalMdShip { // it claims 0h, which isn't an answer
			return out, problem(http.StatusUnprocessableEntity, "Say how many hours you counted in its JOURNAL.md (approved_seconds).")
		}
		if err := checkOverride(&s, seconds, d.OverrideReason); err != nil {
			return out, err
		}
		if d.TechnicalFeatures == "" {
			return out, problem(http.StatusUnprocessableEntity, "Say which technical features account for these hours: it goes to the Unified YSWS DB.")
		}
		if err := deflate(s.NewSeconds, seconds); err != nil {
			return out, err
		}
		s.TechnicalFeatures = &d.TechnicalFeatures
		event.Kind, event.Seconds = db.ShipEventKindApproval, &seconds
		event.Internal = withOverride(event.Internal, s, seconds)
		s.ApprovedSeconds, s.Feedback, s.InternalNotes = &seconds, nonEmpty(d.Feedback), nonEmpty(d.InternalNotes)
		s.ReviewerID, s.ReviewedAt = &reviewer.ID, &now
		s.Checks, err = json.Marshal(report.Checks)
		if err != nil {
			return out, err
		}
		s.FraudReasons = report.fraudReasons()
		if d.SendToFraud {
			s.FraudReasons = append(s.FraudReasons, "manual")
		}
		if settings.FraudCheckEverything {
			s.FraudReasons = append(s.FraudReasons, "everything")
		}
		// With Robert on, the Fraud Squad checks every software ship
		// (robert.go). Hardware ships have their own fraud check, for flags.
		if a.Robert != nil && !row.Project.Hardware {
			s.FraudReasons = append(s.FraudReasons, "robert")
		}
		switch {
		case len(s.FraudReasons) > 0:
			s.Status = db.SubmissionStatusFraudCheck
			flagged = &db.AddShipEventParams{SubmissionID: s.ID, Kind: db.ShipEventKindFlagged,
				Stage: db.SubmissionStatusFraudCheck, Internal: new(fraudReasonText(s.FraudReasons, report.Checks))}
		case perms.HQReview && seconds <= s.NewSeconds:
			// Over Hackatime always takes a second person, so no shortcut.
			s.Status, s.HqReviewerID, s.HqReviewedAt = db.SubmissionStatusApproved, &reviewer.ID, &now
			finalize = true
		default:
			s.Status = db.SubmissionStatusAwaitingHq
		}

	case s.Status == db.SubmissionStatusFraudCheck: // passing the fraud check
		if d.OverrideReason != "" {
			if projectkind.OfShip(s) == projectkind.JournalMdShip {
				return out, problem(http.StatusUnprocessableEntity, "The fraud check can only cut hours.")
			}
			source, _ := timeSource(s)
			return out, problem(http.StatusUnprocessableEntity, "The fraud check can only cut hours, so it can't go over %s.", source)
		}
		seconds := *s.ApprovedSeconds
		if d.ApprovedSeconds != nil {
			seconds = *d.ApprovedSeconds
		}
		if seconds < 0 || seconds > *s.ApprovedSeconds {
			return out, problem(http.StatusUnprocessableEntity, "The fraud check can only cut hours: approve at most the %s the reviewer approved.", hoursText(int(*s.ApprovedSeconds)))
		}
		if err := deflate(*s.ApprovedSeconds, seconds); err != nil {
			return out, err
		}
		event.Kind, event.Seconds = db.ShipEventKindFraudPass, &seconds
		s.ApprovedSeconds = &seconds
		if seconds <= s.NewSeconds && projectkind.OfShip(s) != projectkind.JournalMdShip {
			s.OverrideReason = nil // cut back to what Hackatime tracked
		}
		s.FraudReviewerID, s.FraudReviewedAt = &reviewer.ID, &now
		s.Status = db.SubmissionStatusAwaitingHq

	case s.Status == db.SubmissionStatusAwaitingHq: // HQ sign-off
		seconds := *s.ApprovedSeconds
		if d.ApprovedSeconds != nil {
			seconds = *d.ApprovedSeconds
		}
		if projectkind.OfShip(s) == projectkind.JournalMdShip && *s.ApprovedSeconds == 0 && seconds > 0 {
			s.OverrideReason = nil // why a JOURNAL.md shows 0h doesn't explain more
		}
		if err := checkOverride(&s, seconds, d.OverrideReason); err != nil {
			return out, err
		}
		// Over Hackatime always takes a second person, here as well as at
		// the first stage's shortcut, and so do hours a reviewer counted in a
		// JOURNAL.md.
		if seconds > s.NewSeconds && s.ReviewerID != nil && *s.ReviewerID == reviewer.ID {
			if projectkind.OfShip(s) == projectkind.JournalMdShip {
				return out, problem(http.StatusForbidden, "You counted this ship's hours in its JOURNAL.md, so someone else has to sign it off.")
			}
			source, _ := timeSource(s)
			return out, problem(http.StatusForbidden, "You approved this over %s's hours, so someone else has to sign it off.", source)
		}
		if err := deflate(*s.ApprovedSeconds, seconds); err != nil {
			return out, err
		}
		// Edits to the first review: what goes to the Unified YSWS DB is the
		// ship's, so that's what changes. Its approval event keeps what the
		// reviewer wrote, and a note says what it was.
		var was []string
		if d.TechnicalFeatures != "" && d.TechnicalFeatures != deref(s.TechnicalFeatures) {
			was = append(was, "Technical features were: "+orNone(s.TechnicalFeatures))
			s.TechnicalFeatures = &d.TechnicalFeatures
		}
		if d.Justification != nil && *d.Justification != deref(s.InternalNotes) {
			was = append(was, "Justification was: "+orNone(s.InternalNotes))
			s.InternalNotes = nonEmpty(*d.Justification)
		}
		if len(was) > 0 {
			edited = &db.AddShipEventParams{SubmissionID: s.ID, Kind: db.ShipEventKindInternalComment, ActorID: &reviewer.ID,
				Stage: db.SubmissionStatusAwaitingHq, Internal: new("Edited the review when signing off.\n" + strings.Join(was, "\n"))}
		}
		event.Kind, event.Seconds = db.ShipEventKindFinalApproval, &seconds
		if d.OverrideReason != "" {
			event.Internal = withOverride(event.Internal, s, seconds)
		}
		s.ApprovedSeconds = &seconds
		if d.Feedback != "" {
			s.Feedback = nonEmpty(d.Feedback)
		}
		s.Status, s.HqReviewerID, s.HqReviewedAt = db.SubmissionStatusApproved, &reviewer.ID, &now
		finalize = true
	}

	saved, err := q.SaveSubmissionReview(ctx, db.SaveSubmissionReviewParams{
		ID: s.ID, Status: s.Status, ApprovedSeconds: s.ApprovedSeconds, Feedback: s.Feedback, InternalNotes: s.InternalNotes,
		ReviewerID: s.ReviewerID, ReviewedAt: s.ReviewedAt, Checks: s.Checks, FraudReasons: s.FraudReasons,
		FraudReviewerID: s.FraudReviewerID, FraudReviewedAt: s.FraudReviewedAt, HqReviewerID: s.HqReviewerID, HqReviewedAt: s.HqReviewedAt,
		OverrideReason: s.OverrideReason, TechnicalFeatures: s.TechnicalFeatures, DeflationReason: s.DeflationReason,
		ReturnedTo: s.ReturnedTo,
	})
	if err != nil {
		return out, err
	}
	out.Submission = saved
	if edited != nil {
		if _, err := q.AddShipEvent(ctx, *edited); err != nil {
			return out, err
		}
	}
	event.Stage = before
	if out.Event, err = q.AddShipEvent(ctx, event); err != nil {
		return out, err
	}
	// Its pay, as of now (reviewpay.go).
	if err := priceReview(ctx, q, out.Event); err != nil {
		return out, err
	}
	// The reviewer hears from HQ, or that it's theirs to change.
	if d.ReviewerFeedback != "" {
		if err := a.addReviewFeedback(ctx, q, row.Project, reviewed, out.Event, reviewer.Name, d.ReviewerFeedback); err != nil {
			return out, err
		}
	}
	if d.Action == "send_back" && saved.ReturnedTo != nil {
		if err := a.addSentBackDM(ctx, q, row.Project, reviewed, reviewer.Name, d.InternalNotes); err != nil {
			return out, err
		}
	}
	if flagged != nil {
		if _, err := q.AddShipEvent(ctx, *flagged); err != nil {
			return out, err
		}
	}
	// Every hard reject gets a check: upheld already when HQ or an admin
	// made it, waiting otherwise. Reviewer pay goes by it.
	if event.BlocksResubmit {
		check := db.AddHardRejectCheckParams{ShipEventID: out.Event.ID, SubmissionID: s.ID, Held: held}
		if !held {
			check.Verdict, check.CheckedBy, check.CheckedAt, check.Note = new(verdictUpheld), &reviewer.ID, &now, new("Made by HQ or an admin.")
		}
		if err := q.AddHardRejectCheck(ctx, check); err != nil {
			return out, err
		}
	}
	// Robert hears soon: it's withdrawn if it left the fraud check before
	// the Fraud Squad looked, and given its outcome once it's decided.
	if err := q.CheckRobertShipSoon(ctx, s.ID); err != nil {
		return out, err
	}
	// Tickets, Please DMs them when it's signed off or rejected.
	switch {
	case finalize:
		if out.StampsPaid, out.Boxes, err = a.payOut(ctx, q, owner.ID, saved); err != nil {
			return out, err
		}
		if err := addProjectDM(ctx, q, row.Project, &saved.ID, db.ProjectDmKindApproved,
			a.approvedDM(row.Project, saved, out.StampsPaid, len(out.Boxes))); err != nil {
			return out, err
		}
	case saved.Status == db.SubmissionStatusRejected:
		if err := addProjectDM(ctx, q, row.Project, &saved.ID, db.ProjectDmKindRejected,
			a.rejectedDM(row.Project, d.Feedback, d.BlockResubmit, out.StampsForfeited)); err != nil {
			return out, err
		}
		if err := rejectedMovedShip(ctx, q, saved, &reviewer.ID, ""); err != nil {
			return out, err
		}
	}
	return out, tx.Commit(ctx)
}

// sentBack is a ship returned to the first stage, with every decision on it
// cleared. Its events keep the history.
func sentBack(s db.Submission) db.Submission {
	s.Status = db.SubmissionStatusPending
	s.ApprovedSeconds, s.Feedback, s.InternalNotes = nil, nil, nil
	s.ReviewerID, s.ReviewedAt = nil, nil
	s.Checks, s.FraudReasons = nil, []string{}
	s.FraudReviewerID, s.FraudReviewedAt = nil, nil
	s.HqReviewerID, s.HqReviewedAt = nil, nil
	s.OverrideReason, s.TechnicalFeatures, s.DeflationReason = nil, nil, nil
	s.ReturnedTo = nil
	return s
}

// checkOverride checks approving seconds on a ship, and sets or clears its
// override reason. More than Hackatime tracked needs a reason: a new one, or
// (at HQ) the one the reviewer already gave. A JOURNAL.md ship claims
// nothing, so its hours always need one, 0 too, as cutting to 0 does on any
// other ship.
func checkOverride(s *db.Submission, seconds int32, reason string) error {
	switch {
	case seconds < 0:
		return problem(http.StatusUnprocessableEntity, "approved_seconds can't be negative.")
	case seconds <= s.NewSeconds && projectkind.OfShip(*s) != projectkind.JournalMdShip:
		s.OverrideReason = nil
	case reason != "":
		s.OverrideReason = &reason
	case s.OverrideReason == nil && projectkind.OfShip(*s) == projectkind.JournalMdShip:
		return problem(http.StatusUnprocessableEntity, "Say how you counted the hours in its JOURNAL.md.")
	case s.OverrideReason == nil:
		source, verb := timeSource(*s)
		return problem(http.StatusUnprocessableEntity,
			"That's more than the %s %s %s. Say why you're going over.", hoursText(int(s.NewSeconds)), source, verb)
	}
	return nil
}

// timeSource is where a ship's time came from, and what it did with it, for
// messages about going over it. A JOURNAL.md ship claims none: its reviewer
// counts the hours and says how as the override reason, so its messages
// don't say "over".
func timeSource(s db.Submission) (source, verb string) {
	if s.Journal {
		return "its journal", "claimed"
	}
	return "Hackatime", "tracked"
}

// withOverride adds the override reason to an approval's notes, so the
// timeline shows it.
func withOverride(notes *string, s db.Submission, seconds int32) *string {
	if s.OverrideReason == nil {
		return notes
	}
	line := "Hours counted in its JOURNAL.md: " + *s.OverrideReason
	if projectkind.OfShip(s) != projectkind.JournalMdShip {
		source, verb := timeSource(s)
		line = fmt.Sprintf("Over %s (%s of %s %s): %s", source, hoursText(int(seconds)), hoursText(int(s.NewSeconds)), verb, *s.OverrideReason)
	}
	if notes == nil {
		return &line
	}
	return new(*notes + "\n" + line)
}

const assigningMessage = "This ship is being offered to waiting reviewers. Check the queue again shortly."

// checkClaim refuses to let reviewer act on a ship someone else is holding.
func checkClaim(ctx context.Context, q *db.Queries, s db.Submission, reviewer *db.User) error {
	now := time.Now()
	if s.Offering && s.Status == db.SubmissionStatusPending {
		if auth.Token(ctx) != nil {
			return problem(http.StatusForbidden, offerSessionMessage)
		}
		if s.ClaimedBy == nil || s.ClaimExpiresAt == nil || !s.ClaimExpiresAt.After(now) {
			return problem(http.StatusConflict, assigningMessage)
		}
	}
	if s.ClaimedBy == nil || *s.ClaimedBy == reviewer.ID || !s.ClaimExpiresAt.After(now) {
		return nil
	}
	holder, err := q.GetUser(ctx, *s.ClaimedBy)
	if err != nil {
		return err
	}
	return problem(http.StatusConflict, "%s is reviewing this right now (until %s UTC).", holder.Name, s.ClaimExpiresAt.UTC().Format("15:04"))
}

// payOut pays stamps for a signed-off ship and grants a box for every
// milestone its owner has now reached, and for every per-project milestone
// its project has. The owner's row has to be locked.
func (a *API) payOut(ctx context.Context, q *db.Queries, ownerID int64, s db.Submission) (int64, []db.Box, error) {
	after, err := q.ApprovedSecondsForUser(ctx, ownerID)
	if err != nil {
		return 0, nil, err
	}
	before := after - int64(*s.ApprovedSeconds)
	// Paying on the running total means rounding never loses anyone a
	// stamp: 60 approved hours is always exactly 60 hours of stamps,
	// however it was split up.
	paid := a.stampsFor(after) - a.stampsFor(before)
	if paid > 0 {
		if _, err := q.AddStampEntry(ctx, db.AddStampEntryParams{
			UserID: ownerID, Kind: db.StampEntryKindPayout, Amount: int32(paid), SubmissionID: &s.ID,
		}); err != nil {
			return 0, nil, err
		}
		// A Golden Spike on the project pays 10% more, as its own entry.
		spiked, err := q.ProjectHasStampMultiplier(ctx, &s.ProjectID)
		if err != nil {
			return 0, nil, err
		}
		if bonus := stampBonus(paid); spiked && bonus > 0 {
			if _, err := q.AddStampEntry(ctx, db.AddStampEntryParams{
				UserID: ownerID, Kind: db.StampEntryKindBonus, Amount: int32(bonus), SubmissionID: &s.ID,
			}); err != nil {
				return 0, nil, err
			}
			paid += bonus
		}
	}
	boxes, err := q.GrantMilestoneBoxes(ctx, db.GrantMilestoneBoxesParams{UserID: ownerID, ApprovedSeconds: int32(after)})
	if err != nil {
		return 0, nil, err
	}
	project, err := q.ApprovedSecondsForProject(ctx, s.ProjectID)
	if err != nil {
		return 0, nil, err
	}
	projectBoxes, err := q.GrantProjectMilestoneBoxes(ctx, db.GrantProjectMilestoneBoxesParams{
		UserID: ownerID, ProjectID: s.ProjectID, ApprovedSeconds: int32(project),
	})
	return paid, append(boxes, projectBoxes...), err
}

// addComment adds a comment to a ship: for the participant, or internal for
// reviewers only.
func (a *API) addComment(ctx context.Context, author *db.User, submissionID int64, message string, internal bool) (db.ShipEvent, error) {
	message = strings.TrimSpace(message)
	switch {
	case message == "":
		return db.ShipEvent{}, problem(http.StatusUnprocessableEntity, "Write something first.")
	case len(message) > 5000:
		return db.ShipEvent{}, problem(http.StatusUnprocessableEntity, "Keep comments under 5,000 characters.")
	}
	row, err := a.Queries.GetSubmissionForReview(ctx, submissionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.ShipEvent{}, problem(http.StatusNotFound, "That submission doesn't exist.")
	}
	if err != nil {
		return db.ShipEvent{}, err
	}
	if row.User.ID == author.ID {
		return db.ShipEvent{}, problem(http.StatusForbidden, "You can't review your own project.")
	}
	params := db.AddShipEventParams{SubmissionID: submissionID, Kind: db.ShipEventKindComment, ActorID: &author.ID,
		Stage: row.Submission.Status, Message: &message}
	if internal {
		params.Kind, params.Message, params.Internal = db.ShipEventKindInternalComment, nil, &message
	}
	return a.Queries.AddShipEvent(ctx, params)
}

// editDecision changes the words on a reviewer's latest approval or
// rejection of a ship (Sidekick's UPDATE_REVIEW_ACTION). Hours can only
// change while the approval is waiting for the fraud check or HQ: once it's
// signed off, stamps have been paid on it.
func (a *API) editDecision(ctx context.Context, actor *db.User, submissionID int64, kind db.ShipEventKind,
	feedback string, internal *string, seconds *int32) error {
	feedback = strings.TrimSpace(feedback)
	if len(feedback) > 5000 || (internal != nil && len(*internal) > 5000) {
		return problem(http.StatusUnprocessableEntity, "Keep feedback and notes under 5,000 characters.")
	}
	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := a.Queries.WithTx(tx)
	s, err := q.LockSubmission(ctx, submissionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem(http.StatusNotFound, "That submission doesn't exist.")
	}
	if err != nil {
		return err
	}
	event, err := q.LockLatestShipEvent(ctx, db.LockLatestShipEventParams{SubmissionID: s.ID, Kind: kind, ActorID: &actor.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		return problem(http.StatusNotFound, "There's no %s by them on that ship to edit.", kind)
	}
	if err != nil {
		return err
	}
	// Whether this event is the decision the ship is at now, as opposed to
	// one that was sent back or superseded.
	current := s.ReviewerID != nil && *s.ReviewerID == actor.ID &&
		((kind == db.ShipEventKindApproval && s.ApprovedSeconds != nil) || (kind == db.ShipEventKindRejection && s.Status == db.SubmissionStatusRejected))
	if seconds != nil {
		switch {
		case kind != db.ShipEventKindApproval:
			return problem(http.StatusBadRequest, "Only approvals have hours.")
		case !current || (s.Status != db.SubmissionStatusFraudCheck && s.Status != db.SubmissionStatusAwaitingHq):
			return problem(http.StatusBadRequest, "Hours can only change before the approval is signed off; tickets may already have been paid on it.")
		case *seconds > s.NewSeconds && *s.ApprovedSeconds == 0 && projectkind.OfShip(s) == projectkind.JournalMdShip:
			return problem(http.StatusBadRequest, "Hours can't go above 0: the approval didn't say how it counted them in its JOURNAL.md.")
		case *seconds < 0 || (*seconds > s.NewSeconds && s.OverrideReason == nil):
			source, verb := timeSource(s)
			return problem(http.StatusBadRequest, "Hours have to be between 0 and what %s %s, unless the approval gave a reason for going over.", source, verb)
		}
		event.Seconds = seconds
		s.ApprovedSeconds = seconds
	}
	notes := event.Internal // left as it was unless a new one was sent
	if internal != nil {
		notes = nonEmpty(strings.TrimSpace(*internal))
	}
	if _, err := q.EditShipEvent(ctx, db.EditShipEventParams{ID: event.ID, Seconds: event.Seconds, Message: nonEmpty(feedback), Internal: notes}); err != nil {
		return err
	}
	if current {
		if err := q.SetSubmissionMessages(ctx, db.SetSubmissionMessagesParams{ID: s.ID, ApprovedSeconds: s.ApprovedSeconds,
			Feedback: nonEmpty(feedback), InternalNotes: notes}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
