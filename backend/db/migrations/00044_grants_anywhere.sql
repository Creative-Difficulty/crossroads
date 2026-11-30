-- +goose Up

-- A grant can be sold in the shop too, not only the Smugglers' Emporium
-- (migration 22 kept them there). Whether any item is in the Emporium is
-- its emporium flag and nothing else. Grants already in the Emporium stay.
alter table shop_items drop constraint shop_items_grants_in_emporium;

-- +goose Down
-- Fails if a grant is in the shop: move it to the Emporium first.
alter table shop_items add constraint shop_items_grants_in_emporium check (kind <> 'grant' or emporium);
