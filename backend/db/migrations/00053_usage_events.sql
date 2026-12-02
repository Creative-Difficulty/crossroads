-- +goose Up

-- How reviewers and admins use the platform (api/usage.go): which pages and
-- tabs they open, which resources on a ship they open (the demo, the repo,
-- Telescreen…), which panels they expand and how long they look at each
-- part of a review, and which fields they edit. Only staff pages record
-- these; participants are never tracked. Names are short slugs set in the
-- frontend (data-track), never free text, so nothing anyone typed is kept.
create table usage_events (
    id bigint generated always as identity primary key,
    user_id bigint not null references users (id),
    at timestamptz not null default now(),
    kind text not null check (kind in ('page', 'link', 'panel', 'view', 'edit', 'action')),
    target text not null check (target ~ '^[a-z0-9_.:-]{1,80}$'),
    page text not null default '' check (page ~ '^[a-z0-9_.:/-]{0,100}$'),
    submission_id bigint, -- no foreign key: a bad id from a page shouldn't lose the batch
    ms integer check (ms between 0 and 86400000) -- how long: a view's time on screen
);

create index on usage_events (at);
create index on usage_events (user_id, submission_id, at) where submission_id is not null;

-- +goose Down
drop table usage_events;
