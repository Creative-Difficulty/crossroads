-- +goose Up

-- Featured items come first in the shop's default order, ahead of what's on
-- sale (platform/src/routes/(app)/shop/+page.svelte).
alter table shop_items add column featured boolean not null default false;

-- +goose Down

alter table shop_items drop column featured;
