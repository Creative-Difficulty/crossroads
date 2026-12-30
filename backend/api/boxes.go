package api

// Boxes come from milestones (see payOut in stages.go), from admins, or from
// picking the week's top reviewer (derby.go). A
// per-project milestone's box comes with the project that passed it. Opening
// one rolls a special stamp from its box type's drops, skipping stamp types
// whose supply has run out.

import (
	"crypto/rand"
	"errors"
	"log"
	"math/big"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

type boxJSON struct {
	ID          int64  `json:"id"`
	BoxTypeID   int64  `json:"box_type_id"`
	MilestoneID *int64 `json:"milestone_id"` // null if an admin gave it or it was won
	ProjectID   *int64 `json:"project_id"`   // the project it came with, if any
	// The Monday (YYYY-MM-DD) of the review derby week it was won in, if it was.
	DerbyWeek      *string    `json:"derby_week"`
	GrantedAt      time.Time  `json:"granted_at"`
	OpenedAt       *time.Time `json:"opened_at"`
	SpecialStampID *int64     `json:"special_stamp_id"` // what it dropped, once opened
}

func toBoxJSON(b db.Box, specialStampID *int64) boxJSON {
	var derbyWeek *string
	if b.DerbyWeek != nil {
		day := b.DerbyWeek.Format(time.DateOnly)
		derbyWeek = &day
	}
	return boxJSON{
		ID:             b.ID,
		BoxTypeID:      b.BoxTypeID,
		MilestoneID:    b.MilestoneID,
		ProjectID:      b.ProjectID,
		GrantedAt:      b.GrantedAt,
		OpenedAt:       b.OpenedAt,
		SpecialStampID: specialStampID,

		DerbyWeek: derbyWeek,
	}
}

type specialStampTypeJSON struct {
	ID          int64                 `json:"id"`
	Name        string                `json:"name"`
	Description string                `json:"description"`
	ImageURL    *string               `json:"image_url"`
	Rarity      db.SpecialStampRarity `json:"rarity"`
	Effect      db.SpecialStampEffect `json:"effect"`
}

func toSpecialStampTypeJSON(t db.SpecialStampType) specialStampTypeJSON {
	return specialStampTypeJSON{
		ID:          t.ID,
		Name:        t.Name,
		Description: t.Description,
		ImageURL:    t.ImageUrl,
		Rarity:      t.Rarity,
		Effect:      t.Effect,
	}
}

type specialStampJSON struct {
	ID           int64                `json:"id"`
	Type         specialStampTypeJSON `json:"type"`
	BoxID        *int64               `json:"box_id"`        // null if an admin gave it or it was claimed
	SubmissionID *int64               `json:"submission_id"` // set once it's been used
	AcquiredAt   time.Time            `json:"acquired_at"`
	// Its own traits, fixed when it was made: its tilt in degrees wherever
	// it's stuck, and a seed for working out more later (shine, wear).
	Rotation float32 `json:"rotation"`
	Seed     int32   `json:"seed"`
	// Set once it's stuck on a project; it's in the stamp box until then.
	ProjectID *int64 `json:"project_id"`
	// Null for one an admin gave that its owner hasn't seen come out yet:
	// Home opens with it until they have.
	SeenAt *time.Time `json:"seen_at"`
	// Coupons: the shop item it's stuck on, and the order that used it up.
	ShopItemID *int64 `json:"shop_item_id"`
	OrderID    *int64 `json:"order_id"`
	// A Stamp of Excellence: the project it was awarded to, the only one it
	// can go on (featured.go).
	AwardedProjectID *int64 `json:"awarded_project_id"`
	// The order it came with, for a stamp a shop item gives.
	BoughtWithOrderID *int64 `json:"bought_with_order_id"`
}

func toSpecialStampJSON(s db.SpecialStamp, t db.SpecialStampType) specialStampJSON {
	return specialStampJSON{
		ID:           s.ID,
		Type:         toSpecialStampTypeJSON(t),
		BoxID:        s.BoxID,
		SubmissionID: s.SubmissionID,
		AcquiredAt:   s.AcquiredAt,
		Rotation:     s.Rotation,
		Seed:         s.Seed,
		ProjectID:    s.ProjectID,
		SeenAt:       s.SeenAt,
		ShopItemID:   s.ShopItemID,
		OrderID:      s.OrderID,

		AwardedProjectID:  s.AwardedProjectID,
		BoughtWithOrderID: s.BoughtWithOrderID,
	}
}

func (a *API) listBoxes(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	rows, err := a.Queries.ListBoxes(r.Context(), user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	out := []boxJSON{}
	for _, row := range rows {
		out = append(out, toBoxJSON(db.Box{
			ID:          row.ID,
			BoxTypeID:   row.BoxTypeID,
			MilestoneID: row.MilestoneID,
			GrantedAt:   row.GrantedAt,
			OpenedAt:    row.OpenedAt,
			ProjectID:   row.ProjectID,

			DerbyWeek: row.DerbyWeek,
		}, row.SpecialStampID))
	}
	respond.JSON(w, http.StatusOK, out)
}

type boxTypeJSON struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	ImageURL    *string `json:"image_url"`
	// What can drop right now and the chance of each, from 0 to 1. Stamp
	// types that have run out aren't listed.
	Odds []oddsJSON `json:"odds"`
}

type oddsJSON struct {
	SpecialStampType specialStampTypeJSON `json:"special_stamp_type"`
	Chance           float64              `json:"chance"`
}

// listBoxTypes lists every box type with its current odds, so people can see
// exactly what they might get.
func (a *API) listBoxTypes(w http.ResponseWriter, r *http.Request) {
	boxTypes, err := a.Queries.ListBoxTypes(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	drops, err := a.Queries.ListAvailableDrops(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	out := []boxTypeJSON{}
	for _, boxType := range boxTypes {
		available := dropsFor(drops, boxType.ID)
		total := 0
		for _, d := range available {
			total += int(d.Weight)
		}
		odds := []oddsJSON{}
		for _, d := range available {
			odds = append(odds, oddsJSON{
				SpecialStampType: toSpecialStampTypeJSON(d.SpecialStampType),
				Chance:           float64(d.Weight) / float64(total),
			})
		}
		out = append(out, boxTypeJSON{
			ID:          boxType.ID,
			Name:        boxType.Name,
			Description: boxType.Description,
			ImageURL:    boxType.ImageUrl,
			Odds:        odds,
		})
	}
	respond.JSON(w, http.StatusOK, out)
}

func dropsFor(drops []db.ListAvailableDropsRow, boxTypeID int64) []db.ListAvailableDropsRow {
	var out []db.ListAvailableDropsRow
	for _, d := range drops {
		if d.BoxTypeID == boxTypeID {
			out = append(out, d)
		}
	}
	return out
}

func (a *API) openBox(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	id, ok := idParam(w, r, "boxID")
	if !ok {
		return
	}
	tx, err := a.Pool.Begin(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := a.Queries.WithTx(tx)

	box, err := q.LockBox(r.Context(), db.LockBoxParams{ID: id, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That box doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if box.OpenedAt != nil {
		respond.Error(w, http.StatusConflict, "You've already opened this box.")
		return
	}
	all, err := q.ListAvailableDrops(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	drops := dropsFor(all, box.BoxTypeID)

	for len(drops) > 0 {
		i, err := roll(drops)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		stampType, err := q.ClaimSpecialStampSupply(r.Context(), drops[i].SpecialStampType.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			// Someone else just got the last one. Roll again without it.
			drops = slices.Delete(drops, i, i+1)
			continue
		}
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		stamp, err := q.CreateSpecialStamp(r.Context(), db.CreateSpecialStampParams{
			UserID:             user.ID,
			SpecialStampTypeID: stampType.ID,
			BoxID:              &box.ID,
		})
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		if err := q.MarkBoxOpened(r.Context(), box.ID); err != nil {
			respond.ServerError(w, r, err)
			return
		}
		if err := tx.Commit(r.Context()); err != nil {
			respond.ServerError(w, r, err)
			return
		}
		respond.JSON(w, http.StatusOK, toSpecialStampJSON(stamp, stampType))
		return
	}
	// Admins can't save a box type without an uncapped drop, so this
	// shouldn't happen.
	log.Printf("box type %d has nothing left to drop", box.BoxTypeID)
	respond.Error(w, http.StatusConflict, "This box has nothing left to drop right now. Let the organizers know!")
}

// roll picks one of drops at random, weighted by their weights.
func roll(drops []db.ListAvailableDropsRow) (int, error) {
	total := int64(0)
	for _, d := range drops {
		total += int64(d.Weight)
	}
	n, err := rand.Int(rand.Reader, big.NewInt(total))
	if err != nil {
		return 0, err
	}
	pick := n.Int64()
	for i, d := range drops {
		if pick < int64(d.Weight) {
			return i, nil
		}
		pick -= int64(d.Weight)
	}
	panic("unreachable")
}

func (a *API) listSpecialStamps(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	rows, err := a.Queries.ListSpecialStamps(r.Context(), user.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	out := []specialStampJSON{}
	for _, row := range rows {
		out = append(out, toSpecialStampJSON(row.SpecialStamp, row.SpecialStampType))
	}
	respond.JSON(w, http.StatusOK, out)
}

// seeSpecialStamp is POST /special-stamps/{stampID}/seen, once a stamp an
// admin gave has come out on Home. Seeing it again changes nothing.
// → 200 SpecialStamp.
func (a *API) seeSpecialStamp(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	id, ok := idParam(w, r, "stampID")
	if !ok {
		return
	}
	stamp, err := a.Queries.MarkSpecialStampSeen(r.Context(), db.MarkSpecialStampSeenParams{ID: id, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That stamp doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	stampType, err := a.Queries.GetSpecialStampType(r.Context(), stamp.SpecialStampTypeID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toSpecialStampJSON(stamp, stampType))
}
