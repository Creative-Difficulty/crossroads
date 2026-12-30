-- +goose Up

-- The hardware bank (api/hardwarebank.go), at the top of the hardware queue,
-- to get that queue down: from starts_at to ends_at each hardware review a
-- reviewer makes puts a ticket in their bank, a soft reject half of one. If
-- the hardware queue goes under unlock_below before ends_at, the bank
-- unlocks (unlocked_at, the first time it's seen there, for good) and every
-- reviewer can claim what's in theirs, rounded up, onto their tickets as a
-- review_bonus entry. If it doesn't, nobody gets it.
create table hardware_banks (
    id bigint generated always as identity primary key,
    starts_at timestamptz not null default now(),
    ends_at timestamptz not null,
    unlock_below integer not null default 5 check (unlock_below > 0),
    unlocked_at timestamptz,
    created_at timestamptz not null default now(),
    check (ends_at > starts_at),
    check (unlocked_at is null or unlocked_at < ends_at)
);

-- Once per reviewer per bank.
create table hardware_bank_claims (
    id bigint generated always as identity primary key,
    bank_id bigint not null references hardware_banks (id),
    reviewer_id bigint not null references users (id),
    tickets integer not null check (tickets > 0),
    ledger_id bigint not null unique references stamp_ledger (id),
    created_at timestamptz not null default now(),
    unique (bank_id, reviewer_id)
);

-- Which events happened in the hardware queue: noted as they're made, so a
-- maker switching their project to software (or back) afterwards doesn't
-- change what's in anyone's bank.
create table hardware_queue_events (
    ship_event_id bigint primary key references ship_events (id)
);

-- +goose StatementBegin
create function note_hardware_queue_event() returns trigger language plpgsql as $$
begin
    if new.stage = 'pending' and exists (
        select 1 from submissions s join projects p on p.id = s.project_id
        where s.id = new.submission_id and p.hardware
    ) then
        insert into hardware_queue_events (ship_event_id) values (new.id);
    end if;
    return new;
end;
$$;
-- +goose StatementEnd

create trigger ship_events_hardware_queue after insert on ship_events
    for each row execute function note_hardware_queue_event();

-- The first one: from now until the end of this Friday, Eastern (midnight
-- going into Saturday), or next Friday's if this one's already over.
insert into hardware_banks (ends_at)
select case when friday > now() then friday else friday + interval '7 days' end
from (select (date_trunc('week', now() at time zone 'America/New_York') + interval '5 days') at time zone 'America/New_York' as friday) f;

-- +goose Down
drop trigger ship_events_hardware_queue on ship_events;
drop function note_hardware_queue_event();
drop table hardware_queue_events;
drop table hardware_bank_claims;
drop table hardware_banks;
