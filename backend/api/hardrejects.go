package api

// The hard reject check. A hard reject from a reviewer without HQ powers
// waits, its ship at reject_check, for HQ or an admin to look it over:
//
//	uphold   it takes effect: the project can't be shipped again, its
//	         tickets are taken back, and its owner is told
//	soften   it goes out as a soft reject, with the reviewer's feedback
//	requeue  the ship goes back to the review queue; its owner is told nothing
//
// Its owner hears nothing until then. One nobody has checked after two days
// is upheld by itself (AutoUpholdHardRejects), if an admin has turned that
// on in the review settings (off by default). Hard rejects from before the check
// existed had already taken effect: upholding one changes nothing, softening
// one lets the project back in, and requeueing one is undoing the rejection.
// Reviewer pay pays a hard reject as a full review only once it's upheld
// (compensation.go).

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"log"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

const (
	verdictUpheld   = "upheld"
	verdictSoftened = "softened"
	verdictRequeued = "requeued"

	// How long a held hard reject waits for a check before it's upheld by
	// itself.
	hardRejectAutoUphold = 48 * time.Hour
)

type hardRejectJSON struct {
	SubmissionID    int64     `json:"submission_id"`
	ProjectID       int64     `json:"project_id"`
	ProjectName     string    `json:"project_name"`
	OwnerName       string    `json:"owner_name"`       // can be one they chose
	OwnerFirstName  string    `json:"owner_first_name"` // legal, from Hack Club Auth: what the Unified YSWS DB gets
	OwnerLastName   string    `json:"owner_last_name"`
	ReviewerName    string    `json:"reviewer_name"`
	Stage           string    `json:"stage"` // where it was rejected: review, fraud, hq
	Feedback        *string   `json:"feedback"`
	Reason          *string   `json:"reason"`
	NewSeconds      int32     `json:"new_seconds"`
	RejectedAt      time.Time `json:"rejected_at"`
	Held            bool      `json:"held"`             // waiting to take effect; false: it already has
	ForfeitedStamps int64     `json:"forfeited_stamps"` // already taken back, for one that took effect
	ShippedAgain    bool      `json:"shipped_again"`
}

// hardRejectChecks is GET /review/hard-rejects (HQ and admins): the hard
// rejects waiting for a check, the oldest first.
func (a *API) hardRejectChecks(w http.ResponseWriter, r *http.Request) {
	if !canManageRejections(auth.User(r.Context())) {
		respond.Error(w, http.StatusForbidden, "Only HQ and admins can check hard rejects.")
		return
	}
	rows, err := a.Queries.ListWaitingHardRejects(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	out := []hardRejectJSON{}
	for _, row := range rows {
		out = append(out, hardRejectJSON{SubmissionID: row.SubmissionID, ProjectID: row.ProjectID, ProjectName: row.ProjectName,
			OwnerName: row.OwnerName, OwnerFirstName: row.OwnerFirstName, OwnerLastName: row.OwnerLastName,
			ReviewerName: row.ReviewerName, Stage: stageName(row.Stage), Feedback: row.Feedback,
			Reason: row.Reason, NewSeconds: row.NewSeconds, RejectedAt: row.CreatedAt, Held: row.Held,
			ForfeitedStamps: row.ForfeitedStamps, ShippedAgain: row.ShippedAgain})
	}
	respond.JSON(w, http.StatusOK, out)
}

// checkHardReject is POST /review/submissions/{submissionID}/hard-reject-check
//
//	{"verdict": "uphold" | "soften" | "requeue", "note": "…", "restore_stamps": true}
//
// for HQ and admins. note is required to requeue (for the reviewer who picks
// it up). restore_stamps gives back the tickets of a hard reject that had
// already taken effect, when softening or requeueing it.
func (a *API) checkHardReject(w http.ResponseWriter, r *http.Request) {
	viewer := auth.User(r.Context())
	if !canManageRejections(viewer) {
		respond.Error(w, http.StatusForbidden, "Only HQ and admins can check hard rejects.")
		return
	}
	id, ok := idParam(w, r, "submissionID")
	if !ok {
		return
	}
	var body struct {
		Verdict       string `json:"verdict"`
		Note          string `json:"note"`
		RestoreStamps bool   `json:"restore_stamps"`
	}
	if !decode(w, r, &body) {
		return
	}
	body.Note = strings.TrimSpace(body.Note)
	switch {
	case body.Verdict != "uphold" && body.Verdict != "soften" && body.Verdict != "requeue":
		respond.Error(w, http.StatusUnprocessableEntity, `verdict has to be "uphold", "soften" or "requeue".`)
		return
	case body.Verdict == "requeue" && body.Note == "":
		respond.Error(w, http.StatusUnprocessableEntity, "Say why it's going back in the queue, for the reviewer who picks it up.")
		return
	case len(body.Note) > 5000:
		respond.Error(w, http.StatusUnprocessableEntity, "Keep the note under 5,000 characters.")
		return
	}
	if err := a.applyHardRejectCheck(r, viewer, id, body.Verdict, body.Note, body.RestoreStamps); err != nil {
		respondProblem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) applyHardRejectCheck(r *http.Request, viewer *db.User, id int64, verdict, note string, restore bool) error {
	ctx := r.Context()
	row, err := a.Queries.GetSubmissionForReview(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return problem(http.StatusNotFound, "That submission doesn't exist.")
	}
	if err != nil {
		return err
	}
	if row.User.ID == viewer.ID {
		return problem(http.StatusForbidden, "You can't check a rejection of your own project.")
	}
	// One that already took effect, requeued, is a plain undo: reopen does
	// it all, and marks the check.
	if verdict == "requeue" && row.Submission.Status == db.SubmissionStatusRejected {
		if _, err := a.waitingHardReject(ctx, a.Queries, id); err != nil {
			return err
		}
		return a.reopen(r, viewer, id, note, restore)
	}
	return a.settleHardReject(ctx, row, &viewer.ID, verdict, note, restore)
}

// settleHardReject records the check of the ship's waiting hard reject, by
// someone (by) or, nil, by itself.
func (a *API) settleHardReject(ctx context.Context, row db.GetSubmissionForReviewRow, by *int64, verdict, note string, restore bool) error {
	id := row.Submission.ID
	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := a.Queries.WithTx(tx)
	if _, err := q.LockUser(ctx, row.User.ID); err != nil {
		return err
	}
	check, err := a.waitingHardReject(ctx, q, id)
	if err != nil {
		return err
	}
	s, err := q.LockSubmission(ctx, id)
	if err != nil {
		return err
	}
	event, err := q.GetShipEvent(ctx, check.ShipEventID)
	if err != nil {
		return err
	}
	// Robert hears how it ended (robert.go).
	if err := q.CheckRobertShipSoon(ctx, id); err != nil {
		return err
	}
	verdictNote := nonEmpty(note)
	record := func(v, line string) error {
		if err := q.SetHardRejectVerdict(ctx, db.SetHardRejectVerdictParams{ShipEventID: check.ShipEventID, Verdict: &v,
			CheckedBy: by, Note: verdictNote}); err != nil {
			return err
		}
		// One that upheld itself has no one to put on the timeline: the
		// hard reject itself is there, and the check is kept above.
		if by == nil {
			return nil
		}
		if note != "" {
			line += "\n" + note
		}
		_, err := q.AddShipEvent(ctx, db.AddShipEventParams{SubmissionID: s.ID, Kind: db.ShipEventKindInternalComment,
			ActorID: by, Stage: s.Status, Internal: &line})
		return err
	}
	save := func() error {
		_, err := q.SaveSubmissionReview(ctx, db.SaveSubmissionReviewParams{
			ID: s.ID, Status: s.Status, ApprovedSeconds: s.ApprovedSeconds, Feedback: s.Feedback, InternalNotes: s.InternalNotes,
			ReviewerID: s.ReviewerID, ReviewedAt: s.ReviewedAt, Checks: s.Checks, FraudReasons: s.FraudReasons,
			FraudReviewerID: s.FraudReviewerID, FraudReviewedAt: s.FraudReviewedAt, HqReviewerID: s.HqReviewerID, HqReviewedAt: s.HqReviewedAt,
			OverrideReason: s.OverrideReason, TechnicalFeatures: s.TechnicalFeatures, DeflationReason: s.DeflationReason,
			ReturnedTo: s.ReturnedTo,
		})
		return err
	}
	feedback := deref(event.Message)

	switch {
	case s.Status == db.SubmissionStatusRejectCheck && verdict == "uphold":
		s.Status, s.ApprovedSeconds, s.Feedback = db.SubmissionStatusRejected, nil, nonEmpty(feedback)
		if err := save(); err != nil {
			return err
		}
		reason := cmp.Or(deref(event.Internal), "Hard-rejected.")
		if err := q.BlockResubmit(ctx, db.BlockResubmitParams{ID: s.ProjectID, ResubmitBlockedBy: event.ActorID, ResubmitBlockReason: &reason}); err != nil {
			return err
		}
		forfeited, err := forfeitStamps(ctx, q, s.ProjectID, by)
		if err != nil {
			return err
		}
		if err := record(verdictUpheld, "Checked the hard reject: upheld, so it's taken effect."); err != nil {
			return err
		}
		if err := addProjectDM(ctx, q, row.Project, &s.ID, db.ProjectDmKindRejected, a.rejectedDM(row.Project, feedback, true, forfeited)); err != nil {
			return err
		}
		automatic := ""
		if by == nil {
			automatic = "This hard reject was confirmed automatically: nobody checked it within two days."
		}
		if err := rejectedMovedShip(ctx, q, s, cmp.Or(by, event.ActorID), automatic); err != nil {
			return err
		}

	case s.Status == db.SubmissionStatusRejectCheck && verdict == "soften":
		s.Status, s.ApprovedSeconds, s.Feedback = db.SubmissionStatusRejected, nil, nonEmpty(feedback)
		if err := save(); err != nil {
			return err
		}
		if err := record(verdictSoftened, "Checked the hard reject: sent out as a soft reject instead."); err != nil {
			return err
		}
		if err := addProjectDM(ctx, q, row.Project, &s.ID, db.ProjectDmKindRejected, a.rejectedDM(row.Project, feedback, false, 0)); err != nil {
			return err
		}
		if err := rejectedMovedShip(ctx, q, s, cmp.Or(by, event.ActorID), ""); err != nil {
			return err
		}

	case s.Status == db.SubmissionStatusRejectCheck: // requeue
		s = sentBack(s)
		if err := save(); err != nil {
			return err
		}
		if err := q.SetHardRejectVerdict(ctx, db.SetHardRejectVerdictParams{ShipEventID: check.ShipEventID, Verdict: new(verdictRequeued),
			CheckedBy: by, Note: verdictNote}); err != nil {
			return err
		}
		if _, err := q.AddShipEvent(ctx, db.AddShipEventParams{SubmissionID: s.ID, Kind: db.ShipEventKindReopened,
			ActorID: by, Stage: db.SubmissionStatusRejectCheck, Internal: new("Checked the hard reject: back to the queue.\n" + note)}); err != nil {
			return err
		}

	case verdict == "uphold": // already in effect
		if err := record(verdictUpheld, "Checked the hard reject: upheld."); err != nil {
			return err
		}

	default: // soften one already in effect: let the project back in
		project, err := q.AllowResubmit(ctx, s.ProjectID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := record(verdictSoftened, "Checked the hard reject: not upheld, so the project can be shipped again."); err != nil {
			return err
		}
		if err == nil { // it was still blocked
			var restored int64
			if restore && by != nil {
				if restored, err = restoreStamps(ctx, q, s.ProjectID, *by); err != nil {
					return err
				}
			}
			if err := addProjectDM(ctx, q, project, nil, db.ProjectDmKindResubmitAllowed, a.resubmitAllowedDM(project, restored)); err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

// waitingHardReject is the ship's hard reject waiting for a check, locked.
func (a *API) waitingHardReject(ctx context.Context, q *db.Queries, id int64) (db.HardRejectCheck, error) {
	check, err := q.LockWaitingHardReject(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return check, problem(http.StatusConflict, "There's no hard reject waiting for a check on this ship: someone may have just checked it. Reload.")
	}
	return check, err
}

// AutoUpholdHardRejects upholds the held hard rejects nobody has checked in
// hardRejectAutoUphold, as if HQ had: the project can't be shipped again, its
// tickets are taken back, and its owner is told. Off in the review settings,
// it does nothing.
func (a *API) AutoUpholdHardRejects(ctx context.Context, now time.Time) error {
	settings, err := a.Queries.GetReviewSettings(ctx)
	if err != nil || !settings.AutoUpholdHardRejects {
		return err
	}
	ids, err := a.Queries.ListOverdueHardRejects(ctx, now.Add(-hardRejectAutoUphold))
	if err != nil {
		return err
	}
	for _, id := range ids {
		row, err := a.Queries.GetSubmissionForReview(ctx, id)
		if err == nil {
			err = a.settleHardReject(ctx, row, nil, "uphold", "Nobody checked it within two days, so it was agreed with automatically.", false)
		}
		// Checked by someone in the meantime: nothing to do.
		var checked *reviewError
		if err != nil && !(errors.As(err, &checked) && checked.Status == http.StatusConflict) {
			log.Printf("auto-upholding the hard reject on ship %d: %v", id, err)
		}
	}
	return nil
}

// RunHardRejectAutoUphold upholds overdue hard rejects every interval until
// ctx is done.
func (a *API) RunHardRejectAutoUphold(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if err := a.AutoUpholdHardRejects(ctx, time.Now()); err != nil && ctx.Err() == nil {
			log.Printf("auto-upholding hard rejects: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
