-- +goose Up
-- Stars people give each other's profiles: one each, and never their own.
create table profile_stars (
    user_id bigint not null references users on delete cascade, -- whose profile
    starrer_id bigint not null references users on delete cascade,
    created_at timestamptz not null default now(),
    primary key (user_id, starrer_id),
    check (user_id <> starrer_id)
);

-- +goose Down
drop table profile_stars;
