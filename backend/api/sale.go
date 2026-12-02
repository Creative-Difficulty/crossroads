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

// salePrice is price with the sale's discount.
func salePrice(price int32) int32 {
	return percentOff(price, salePercent)
}

// percentOff is price less percent, rounded down so it's never less than
// percent off, but never free. It works in int64: a big price times 90
// doesn't fit in an int32, and wrapping made it 1.
func percentOff(price, percent int32) int32 {
	return int32(max(int64(price)*int64(100-percent)/100, 1))
}
