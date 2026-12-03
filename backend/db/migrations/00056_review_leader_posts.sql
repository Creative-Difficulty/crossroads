-- +goose Up

-- Tickets, Please's posts of the top reviewers (api/reviewleaders.go): one
-- row per time a post was due, so each goes out once however many backends
-- are running. A row without a message_ts is a post being sent, or one that
-- failed; it can be claimed again once it's a few minutes old.
create table review_leader_posts (
    due_at timestamptz primary key, -- a Sunday or Wednesday, noon Eastern
    claimed_at timestamptz not null default now(),
    channel_id text,
    message_ts text,
    posted_at timestamptz
);

-- +goose Down
drop table review_leader_posts;
