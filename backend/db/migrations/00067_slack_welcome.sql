-- +goose Up

-- Tickets, Please welcomes people new to Crossroads with a DM
-- (api/welcome.go). It goes out like the DMs about projects, so it's one of
-- them, about no project.
alter type project_dm_kind add value if not exists 'welcome';
alter table project_dms alter column project_id drop not null;

-- Slack channels Tickets, Please adds people to (api/welcome.go): someone new
-- to Crossroads goes into #crossroads, and everyone in #crossroads into
-- #crossroads-station and #crossroads-help. There's one row for each person
-- and channel, ever, so someone who leaves a channel isn't put back in it.
create table slack_channel_invites (
    id bigint generated always as identity primary key,
    slack_id text not null,
    channel_id text not null,
    created_at timestamptz not null default now(),
    -- Inviting: how many tries, the last one's error, and when to try next.
    attempts integer not null default 0,
    error text,
    next_try_at timestamptz not null default now(),
    -- In the channel: invited, or already there.
    invited_at timestamptz,
    -- Given up on: Slack won't let them be invited (a guest, a bot, someone
    -- deactivated). error says why.
    abandoned_at timestamptz,
    unique (slack_id, channel_id),
    constraint slack_channel_invites_done check (invited_at is null or abandoned_at is null)
);

create index slack_channel_invites_to_send on slack_channel_invites (channel_id, next_try_at)
    where invited_at is null and abandoned_at is null;

-- +goose Down
drop table slack_channel_invites;
delete from project_dms where project_id is null;
alter table project_dms alter column project_id set not null;
-- Postgres can't drop an enum value; 'welcome' stays, unused.
