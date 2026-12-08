package api

import (
	"time"

	"github.com/scherepi/crossroads-backend/db"
)

// Until API.SaleEnd, everything in the shop is salePercent off, except
// tickets and price locks: the ticket's price is what qualifying costs, so
// it stays put, and so does the lock on it. Grants aren't either, in the
// shop or not: their price is their rate per approved hour.
const salePercent = 10

type saleJSON struct {
	FullPrice int32     `json:"full_price"` // what it costs once the sale's over
	Percent   int32     `json:"percent"`
	EndsAt    time.Time `json:"ends_at"`
}

// onSale says whether item is discounted at now.
func (a *API) onSale(item db.ShopItem, now time.Time) bool {
	// The Emporium isn't part of the launch sale.
	return now.Before(a.SaleEnd) && !item.Emporium && item.Kind != db.ShopItemKindTicket && item.Kind != db.ShopItemKindPriceLock &&
		item.Kind != db.ShopItemKindGrant
}

// discountJSON is an item's own discount (migration 59): a percent off that
// admins put on it, which leaves its price what it costs without it. It goes
// on anything but the rail pass, its price lock and grants, in the shop or
// the Emporium. It doesn't stack with the launch sale: whichever takes more
// off is the one that counts. A coupon comes off what's left, as it does in
// the sale.
type discountJSON struct {
	FullPrice int32      `json:"full_price"` // what it costs without the discount
	Percent   int32      `json:"percent"`
	EndsAt    *time.Time `json:"ends_at"` // null until an admin takes it off
}

// discountPercent is what item's own discount takes off at now: 0 if it has
// none, or it's over.
func discountPercent(item db.ShopItem, now time.Time) int32 {
	if item.DiscountPercent == nil || item.DiscountEndsAt != nil && !now.Before(*item.DiscountEndsAt) {
		return 0
	}
	return *item.DiscountPercent
}

// takesDiscounts says whether item can have a discount of its own: not the
// rail pass or its price lock, like the sale, and not a grant, whose price is
// its rate per approved hour.
func takesDiscounts(item db.ShopItem) bool {
	return item.Kind != db.ShopItemKindTicket && item.Kind != db.ShopItemKindPriceLock && item.Kind != db.ShopItemKindGrant
}

// percentOff is price less percent, rounded down so it's never less than
// percent off, but never free. It works in int64: a big price times 90
// doesn't fit in an int32, and wrapping made it 1.
func percentOff(price, percent int32) int32 {
	return int32(max(int64(price)*int64(100-percent)/100, 1))
}
