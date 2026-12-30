package api

// The hardware bank, at the top of the hardware queue, to get that queue
// down (migration 78 has the rules): from the bank's start to its end (the
// first runs to Friday midnight, Eastern), each hardware review a reviewer
// makes puts a ticket in their bank, a soft reject half of one. If the
// hardware queue goes under the bank's line (5) before the end, it unlocks
// for good, and each reviewer can claim what's in theirs once, rounded up,
// onto their tickets as a review_bonus entry. Like the rest of their pay, a
// claim waits for an admin to pass their trial. A locked bank is gone at the
// end; an unlocked one can be claimed for a week after.
//
// Banks are tickets only, whatever the reviewer's paid in, and on top of
// their pay: they don't change what a review is worth or how many there are.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

// UnlockHardwareBanks unlocks any running bank whose line the hardware queue
// is under now. It's checked each minute, and whenever someone looks or a
// ship's decided, so a dip under the line isn't missed.
func (a *API) UnlockHardwareBanks(ctx context.Context) {
	if _, err := a.Queries.UnlockHardwareBanks(ctx); err != nil && ctx.Err() == nil {
		log.Printf("unlocking hardware banks: %v", err)
	}
}

// bankTickets is what's in a bank, rounded up to whole tickets.
func bankTickets(halves int64) int32 { return int32((halves + 1) / 2) }

// countedUntil is where a bank stops counting reviews: its end, or now if
// that's sooner.
func countedUntil(bank db.HardwareBank, now time.Time) time.Time {
	if now.Before(bank.EndsAt) {
		return now.Add(time.Minute) // anything decided as this was asked for
	}
	return bank.EndsAt
}

type hardwareBankClaimJSON struct {
	Tickets int32     `json:"tickets"`
	At      time.Time `json:"at"`
}

type hardwareBankJSON struct {
	ID          int64                  `json:"id"`
	StartsAt    time.Time              `json:"starts_at"`
	EndsAt      time.Time              `json:"ends_at"` // when the countdown runs out
	UnlockBelow int32                  `json:"unlock_below"`
	Queue       int64                  `json:"queue"` // hardware ships waiting now
	Unlocked    bool                   `json:"unlocked"`
	Reviews     int64                  `json:"reviews"` // the viewer's hardware reviews in it
	Tickets     float64                `json:"tickets"` // what's in their bank: a soft reject is 0.5
	Payout      int32                  `json:"payout"`  // what a claim gives: tickets, rounded up
	TrialPassed bool                   `json:"trial_passed"`
	Claimed     *hardwareBankClaimJSON `json:"claimed"`
}

// hardwareBankFor is the viewer's bank, or nil if there's none to show. q may
// be in a transaction.
func (a *API) hardwareBankFor(ctx context.Context, q *db.Queries, viewer int64, now time.Time) (*hardwareBankJSON, error) {
	bank, err := q.CurrentHardwareBank(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	queue, err := q.CountHardwareQueue(ctx)
	if err != nil {
		return nil, err
	}
	got, err := q.HardwareBankHalves(ctx, db.HardwareBankHalvesParams{ReviewerID: viewer, Starts: bank.StartsAt, Ends: countedUntil(bank, now)})
	if err != nil {
		return nil, err
	}
	profile, err := q.GetPayProfile(ctx, viewer)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	out := &hardwareBankJSON{ID: bank.ID, StartsAt: bank.StartsAt, EndsAt: bank.EndsAt, UnlockBelow: bank.UnlockBelow, Queue: queue,
		Unlocked: bank.UnlockedAt != nil, Reviews: got.Reviews, Tickets: float64(got.Halves) / 2, Payout: bankTickets(got.Halves),
		TrialPassed: err == nil && profile.TrialPassedAt != nil}
	claim, err := q.GetHardwareBankClaim(ctx, db.GetHardwareBankClaimParams{BankID: bank.ID, ReviewerID: viewer})
	switch {
	case err == nil:
		out.Claimed = &hardwareBankClaimJSON{claim.Tickets, claim.CreatedAt}
	case !errors.Is(err, pgx.ErrNoRows):
		return nil, err
	}
	return out, nil
}

// hardwareBank is GET /review/hardware-bank: the viewer's bank, or null.
func (a *API) hardwareBank(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a.UnlockHardwareBanks(ctx)
	bank, err := a.hardwareBankFor(ctx, a.Queries, auth.User(ctx).ID, time.Now())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, struct {
		Bank *hardwareBankJSON `json:"bank"`
	}{bank})
}

// claimHardwareBank is POST /review/hardware-bank/claim: once the bank's
// unlocked, puts what's in the viewer's onto their tickets, once.
func (a *API) claimHardwareBank(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	viewer := auth.User(ctx)
	a.UnlockHardwareBanks(ctx)
	now := time.Now()

	tx, err := a.Pool.Begin(ctx)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	q := a.Queries.WithTx(tx)
	// One claim at a time per reviewer, like their other tickets.
	if _, err := q.LockUser(ctx, viewer.ID); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	bank, err := a.hardwareBankFor(ctx, q, viewer.ID, now)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	switch {
	case bank == nil:
		respond.Error(w, http.StatusConflict, "There's no hardware bank to claim right now.")
		return
	case bank.Claimed != nil:
		respond.Error(w, http.StatusConflict, "You've already claimed this bank.")
		return
	case !bank.Unlocked:
		respond.Error(w, http.StatusConflict, fmt.Sprintf("The bank unlocks once the hardware queue is under %d.", bank.UnlockBelow))
		return
	case bank.Payout <= 0:
		respond.Error(w, http.StatusConflict, "Your bank is empty: review hardware ships to fill it.")
		return
	case !bank.TrialPassed:
		respond.Error(w, http.StatusConflict, "Your bank is yours to claim once an admin checks your trial reviews.")
		return
	}

	note := fmt.Sprintf("Hardware bank: %s tickets from %d hardware reviews, %s to %s.", trimFloat(bank.Tickets), bank.Reviews, bank.StartsAt.In(reviewZone).Format("Jan 2"),
		bank.EndsAt.Add(-time.Second).In(reviewZone).Format("Jan 2"))
	entry, err := q.AddStampEntry(ctx, db.AddStampEntryParams{UserID: viewer.ID, Kind: db.StampEntryKindReviewBonus, Amount: bank.Payout, Note: &note})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	claim, err := q.CreateHardwareBankClaim(ctx, db.CreateHardwareBankClaimParams{BankID: bank.ID, ReviewerID: viewer.ID, Tickets: bank.Payout, LedgerID: entry.ID})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	bank.Claimed = &hardwareBankClaimJSON{claim.Tickets, claim.CreatedAt}
	respond.JSON(w, http.StatusOK, struct {
		Bank *hardwareBankJSON `json:"bank"`
	}{bank})
}
