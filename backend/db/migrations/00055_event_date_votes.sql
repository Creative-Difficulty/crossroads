-- +goose Up

-- The departure-date poll on Home (api/eventpoll.go): which of the trip's
-- possible departure dates each person would rather leave on. One vote each;
-- voting again changes it.
create table event_date_votes (
    user_id bigint primary key references users (id),
    choice text not null check (choice ~ '^[a-z0-9-]{1,20}$'),
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now()
);

-- +goose Down
drop table event_date_votes;
