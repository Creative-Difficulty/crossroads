-- +goose Up

-- "Connect Lapse" (00081) is gone: unlisted timelapses come from a Lapse
-- program key now (LAPSE_PROGRAM_KEY), so makers don't sign in with Lapse.
-- Timelapses the sync linked stay linked, as if the maker had linked them.
drop table lapse_connections;
alter table project_timelapses drop column source;

-- +goose Down
create table lapse_connections (
    user_id bigint primary key references users (id) on delete cascade,
    lapse_user_id text not null,
    lapse_handle text not null default '',
    access_token bytea,
    expires_at timestamptz,
    connected_at timestamptz not null default now(),
    synced_at timestamptz
);
alter table project_timelapses add column source text not null default 'link'
    check (source in ('link', 'lapse_sync'));
