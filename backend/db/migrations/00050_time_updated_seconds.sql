-- +goose Up

-- A time_updated event (migration 49) says what the ship claims now in
-- seconds, like the decisions that set hours. This is its own migration
-- because Postgres can't use an enum value in the transaction that added it.
alter table ship_events
    drop constraint ship_events_check1,
    add constraint ship_events_seconds_kinds
        check ((kind in ('approval', 'fraud_pass', 'final_approval', 'time_updated')) = (seconds is not null));

-- +goose Down
-- time_updated events lose their seconds, which the old rule doesn't allow.
update ship_events set seconds = null where kind = 'time_updated';
alter table ship_events
    drop constraint ship_events_seconds_kinds,
    add constraint ship_events_check1
        check ((kind in ('approval', 'fraud_pass', 'final_approval')) = (seconds is not null));
