-- +goose Up

-- A hard reject nobody has checked after two days is agreed with (upheld)
-- by itself (api/hardrejects.go), once an admin turns it on. Off to start with.
alter table review_settings add column auto_uphold_hard_rejects boolean not null default false;

-- +goose Down
alter table review_settings drop column auto_uphold_hard_rejects;
