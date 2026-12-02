-- +goose Up

-- Reviewer bonuses (api/reviewbonuses.go) go onto the reviewer's tickets as
-- their own kind of entry. Postgres can't use a new enum value in the
-- transaction that adds it, so the rest is the next migration.
alter type stamp_entry_kind add value if not exists 'review_bonus';

-- +goose Down
-- Postgres can't drop a value from an enum. Left in, it's harmless, and
-- migration 4's down drops the whole type.
