-- +goose Up

-- A hard reject from a reviewer without HQ powers waits at reject_check for
-- HQ or an admin to look it over before it takes effect: until then the
-- project isn't blocked, its tickets aren't taken, and its owner isn't told
-- (api/hardrejects.go). Postgres can't use a new enum value in the
-- transaction that adds it, so the table that goes with it is migration 46.
alter type submission_status add value if not exists 'reject_check';

-- +goose Down
-- 'reject_check' stays in submission_status: Postgres can't drop an enum
-- value. Migration 46's Down moves every ship off it.
select 1;
