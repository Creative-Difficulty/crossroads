-- +goose Up

-- What sort of thing an item is, so the shop can be filtered by it:
-- peripherals, everyday items, games and consoles, or hardware supplies.
-- Null for anything that's none of them (the rail pass, price locks, most
-- stipends), which only shows when no category is picked.
alter table shop_items
    add column category text
        check (category in ('peripherals', 'everyday', 'games', 'hardware'));

-- +goose Down
alter table shop_items drop column category;
