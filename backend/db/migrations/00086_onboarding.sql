-- +goose Up

-- Where someone is in getting started (api/onboarding.go):
--   new    signed in, but hasn't picked up their ticket on /start
--   setup  has their ticket; Home shows what's left to set up
--   done   finished, or was here before there was any of this
-- Everyone already here is done. The default fills them in without touching
-- their rows (so updated_at stays put), and then changes for new people.
create type onboarding_stage as enum ('new', 'setup', 'done');
alter table users add column onboarding_stage onboarding_stage not null default 'done';
alter table users alter column onboarding_stage set default 'new';

-- What someone answered to get their ticket. Only people who joined after
-- this have one.
create table onboardings (
    user_id bigint primary key references users (id) on delete cascade,
    -- What they're here for first: the trip, or the shop's prizes.
    destination text not null check (destination in ('trip', 'shop')),
    -- The hours a week they're planning on.
    weekly_hours smallint not null check (weekly_hours between 1 and 40),
    -- The shape their ticket is punched with.
    punch text not null check (punch in ('star', 'heart', 'bolt', 'moon', 'flower', 'cat')),
    -- The project their answers made, if they had one in mind.
    project_id bigint references projects (id) on delete set null,
    created_at timestamptz not null default now(),
    finished_at timestamptz
);

-- +goose Down
drop table onboardings;
alter table users drop column onboarding_stage;
drop type onboarding_stage;
