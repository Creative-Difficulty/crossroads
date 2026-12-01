-- +goose Up

-- What changed since the project's last approved ship, written by its maker
-- when shipping it again (a re-ship). Null on first ships, and on ships from
-- before re-ships asked for it.
alter table submissions add column changes text;

-- When the ship's time was last counted: when it was shipped, or later if its
-- maker added the time they'd tracked since, while it waited for review. The
-- time it claims runs up to here, so this ends its window (the commits and
-- Hackatime days reviewers see) and starts the next ship's. submitted_at
-- stays when it was shipped, which keeps its place in the queue.
alter table submissions add column counted_at timestamptz;
update submissions set counted_at = submitted_at;
alter table submissions
    alter column counted_at set not null,
    alter column counted_at set default now();

-- Its maker added the time they'd tracked since shipping; seconds is what the
-- ship claims now. Not a review, like a comment: nobody's paid for it.
-- Nothing here uses the new value, so it can be added in the same transaction.
alter type ship_event_kind add value if not exists 'time_updated';

-- +goose Down
-- 'time_updated' stays in ship_event_kind: Postgres can't drop an enum value.
alter table submissions drop column counted_at, drop column changes;
