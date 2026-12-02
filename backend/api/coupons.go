package api

// Coupons: special stamps with the shop_discount effect (migration 54). They
// go on shop items instead of projects. One stuck on an item takes 10% off
// the next time its owner buys that item, and the order uses it up (see
// buy); cancelling the order puts it back in the box. Until it's used it can
// be peeled off, or moved to another item. One coupon per item, so they
// don't stack. On a grant, it's 10% off the whole order, however many
// pieces.

import (
	"errors"
	"fmt"
	"math"
	"net/http"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

const couponPercent = 10

// couponJSON is the coupon the signed-in person stuck on a shop item.
type couponJSON struct {
	StampID   int64                `json:"stamp_id"`
	Type      specialStampTypeJSON `json:"type"`
	Rotation  float32              `json:"rotation"`   // degrees
	FullPrice int32                `json:"full_price"` // what the item costs them without it
	Percent   int32                `json:"percent"`
}

// takesCoupons says whether a coupon can go on item: whatever admins left
// ticked (takes_coupons), but never the rail pass or its price lock, for the
// same reasons as the sale (sale.go).
func takesCoupons(item db.ShopItem) bool {
	return item.TakesCoupons && item.Kind != db.ShopItemKindTicket && item.Kind != db.ShopItemKindPriceLock
}

// couponPrice is price with a coupon's discount.
func couponPrice(price int32) int32 {
	return percentOff(price, couponPercent)
}

// stickCoupon is POST /special-stamps/{stampID}/shop-item with
// {"shop_item_id": 5, "rotation": -6}: sticks a coupon from the box on a
// shop item, or moves it there from another. → 200 specialStampJSON.
func (a *API) stickCoupon(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	id, ok := idParam(w, r, "stampID")
	if !ok {
		return
	}
	var body struct {
		ShopItemID int64   `json:"shop_item_id"`
		Rotation   float64 `json:"rotation"`
	}
	if !decode(w, r, &body) {
		return
	}
	if math.IsNaN(body.Rotation) {
		respond.Error(w, http.StatusUnprocessableEntity, "rotation has to be a number.")
		return
	}
	rotation := float32(min(max(body.Rotation, -45), 45))

	tx, err := a.Pool.Begin(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := a.Queries.WithTx(tx)

	locked, err := q.LockSpecialStamp(r.Context(), db.LockSpecialStampParams{ID: id, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "You don't have that special stamp.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	stamp := locked.SpecialStamp
	switch {
	case locked.Effect != db.SpecialStampEffectShopDiscount:
		respond.Error(w, http.StatusUnprocessableEntity, "Only discount stamps go on things in the shop. Stick this one on a project.")
		return
	case stamp.OrderID != nil:
		respond.Error(w, http.StatusConflict, "That stamp was already used on an order.")
		return
	}
	// Only what's in their shop: the Emporium's items don't exist to anyone
	// not let in, and what can't be sent to them isn't listed.
	item, err := q.GetShopItem(r.Context(), body.ShopItemID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!item.Active || item.Emporium && !user.InEmporium() || !goesTo(item, homeCountry(user.Address)))) {
		respond.Error(w, http.StatusNotFound, "That item isn't in the shop.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if !takesCoupons(item) {
		respond.Error(w, http.StatusUnprocessableEntity, fmt.Sprintf("Discount stamps don't work on %s.", item.Name))
		return
	}
	if stamp.ShopItemID == nil || *stamp.ShopItemID != item.ID {
		stamp, err = q.StickCoupon(r.Context(), db.StickCouponParams{ID: stamp.ID, ShopItemID: &item.ID, Rotation: rotation})
		if db.IsViolation(err, "special_stamps_one_coupon") {
			respond.Error(w, http.StatusConflict, fmt.Sprintf("There's already a stamp on %s. Peel it off first.", item.Name))
			return
		}
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	a.respondStamp(w, r, q, tx, stamp)
}

// peelCoupon is DELETE /special-stamps/{stampID}/shop-item: takes a coupon
// off its item, back into the box. → 200 specialStampJSON.
func (a *API) peelCoupon(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	id, ok := idParam(w, r, "stampID")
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

	locked, err := q.LockSpecialStamp(r.Context(), db.LockSpecialStampParams{ID: id, UserID: user.ID})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "You don't have that special stamp.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	stamp := locked.SpecialStamp
	if stamp.OrderID != nil {
		respond.Error(w, http.StatusConflict, "That stamp was already used on an order.")
		return
	}
	if stamp.ShopItemID != nil {
		if stamp, err = q.PeelCoupon(r.Context(), stamp.ID); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	a.respondStamp(w, r, q, tx, stamp)
}

func (a *API) respondStamp(w http.ResponseWriter, r *http.Request, q *db.Queries, tx pgx.Tx, stamp db.SpecialStamp) {
	t, err := q.GetSpecialStampType(r.Context(), stamp.SpecialStampTypeID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, toSpecialStampJSON(stamp, t))
}
