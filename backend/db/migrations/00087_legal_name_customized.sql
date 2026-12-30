-- +goose Up

-- A legal first/last name corrected by an HQ reviewer (or admin) for the
-- Unified YSWS DB and fulfilment. Hack Club Auth sign-ins leave it alone.
alter table users add column legal_name_customized boolean not null default false;

-- +goose Down
alter table users drop column legal_name_customized;
