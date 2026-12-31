-- +goose Up

-- Telling reviewers about new ships (api/offers.go). A reviewer with nothing
-- to review turns it on and leaves the review page open. A new ship is then
-- held for one of them at a time, a minute each, whoever has waited longest
-- first, before it's anyone's to take from the queue.

-- Reviewers who've asked to be told. One is waiting while their review page
-- keeps asking (seen_at).
create table review_waiters (
    user_id bigint primary key references users (id),
    -- The queues they want to hear about: 'review' (software ships) and
    -- 'hardware'. None is off.
    stages text[] not null default '{}' check (stages <@ array['review', 'hardware']),
    -- A Slack DM with each offer as well.
    dm boolean not null default false,
    -- Since they turned it on, came back to the page, or were last offered a
    -- ship: whoever's is oldest is offered the next one.
    waiting_since timestamptz not null default now(),
    seen_at timestamptz not null default now(),
    -- Offers in a row they let run out. A few turns it off (lapsed), so
    -- someone away from their desk doesn't hold up every ship for a minute.
    misses int not null default 0,
    lapsed boolean not null default false
);

create type review_offer_state as enum (
    'offered',   -- theirs to answer, until expires_at
    'accepted',
    'passed',    -- they said no
    'missed',    -- it ran out
    'withdrawn'  -- the ship was decided or taken some other way meanwhile
);

-- A ship held for a reviewer. While one is open the ship is claimed in their
-- name (submissions.claimed_by) until expires_at, so nobody else can take it.
create table review_offers (
    id bigint generated always as identity primary key,
    submission_id bigint not null references submissions (id),
    user_id bigint not null references users (id),
    state review_offer_state not null default 'offered',
    offered_at timestamptz not null default now(),
    expires_at timestamptz not null,
    ended_at timestamptz,
    -- Each reviewer is offered a ship once.
    unique (submission_id, user_id)
);

create unique index review_offers_one_open_per_ship on review_offers (submission_id) where state = 'offered';
create unique index review_offers_one_open_per_reviewer on review_offers (user_id) where state = 'offered';

-- Whether a ship is still going round the reviewers who are waiting. True
-- from when it's shipped until everyone waiting has had it, which is at once
-- when nobody is. Ships from before this never went round.
alter table submissions add column offering boolean not null default false;
-- Only the shipping endpoint starts an offer round. Imports and old rows
-- remain regular queue items.
create index submissions_claim_holder on submissions (claimed_by, claim_expires_at) where claimed_by is not null;

create index submissions_offering on submissions (id) where offering;

-- +goose Down

drop index submissions_offering;
drop index submissions_claim_holder;
alter table submissions drop column offering;
drop table review_offers;
drop type review_offer_state;
drop table review_waiters;
