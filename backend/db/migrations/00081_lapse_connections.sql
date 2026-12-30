-- +goose Up

-- "Connect Lapse" (api/lapseconnect.go), as Fallen does it: a maker signs in
-- with Lapse once, and Crossroads reads their published timelapses, unlisted
-- ones too, and links the ones on each project's Hackatime projects into
-- project_timelapses, where reviewers already look. The token (30 days, no
-- refresh) is kept encrypted to sync again when they ship; once it runs out
-- the links stay and they're asked to connect again.
create table lapse_connections (
    user_id bigint primary key references users (id) on delete cascade,
    lapse_user_id text not null,
    lapse_handle text not null default '',
    access_token bytea, -- encrypted (api.LapseTokenKey); null once it has stopped working
    expires_at timestamptz,
    connected_at timestamptz not null default now(),
    synced_at timestamptz
);

-- Where a link came from: the maker pasting it, or the sync.
alter table project_timelapses add column source text not null default 'link'
    check (source in ('link', 'lapse_sync'));

-- +goose Down
alter table project_timelapses drop column source;
drop table lapse_connections;
