-- +goose Up

-- Digital items: games, software licences and the like. Only the label is
-- different: they're sold exactly like physical items (api/shop.go shipped).
alter type shop_item_kind add value if not exists 'digital';

-- +goose Down

-- Postgres can't drop a value from an enum. Left in, it's harmless, but
-- digital items go back to being physical, which they work the same as.
update shop_items set kind = 'physical' where kind::text = 'digital';
