-- +goose Up

-- Each review's pay, fixed when it's made (api/reviewpay.go): the rates at
-- the time, a full review's and a soft reject's (a crunch period's if one was
-- on), and the multiplier it earned. What it's worth is the rate for what it
-- turned out to be (a hard reject can still be softened by its check) times
-- the multiplier. Changing a rate later leaves it alone; a crunch period
-- added or changed afterwards reprices the unpaid reviews it covers.
create table review_pay (
    ship_event_id bigint primary key references ship_events (id),
    reviewer_id bigint not null references users (id),
    full_tickets integer not null check (full_tickets >= 0),
    full_cents integer not null check (full_cents >= 0),
    soft_tickets integer not null check (soft_tickets >= 0),
    soft_cents integer not null check (soft_cents >= 0),
    -- 110: 1.1x, for a review that kept or put its reviewer alone in the
    -- lead for the week (Monday to Sunday, Eastern).
    multiplier_pct integer not null default 100 check (multiplier_pct between 100 and 1000),
    lead boolean not null default false,
    priced_at timestamptz not null default now()
);

create index on review_pay (reviewer_id);

-- Every review there's been, at the rates it was worth until now: 4 tickets
-- or 60 cents, or the best crunch period it was made in; a soft reject 1
-- ticket or 15 cents from Nov 25, 2026 at 10:30 AM Eastern, a full review
-- before. No multiplier: it starts now.
insert into review_pay (ship_event_id, reviewer_id, full_tickets, full_cents, soft_tickets, soft_cents, priced_at)
select e.id, e.actor_id, rate.tickets, rate.cents,
    case when e.created_at >= timestamptz '2026-11-25 10:30:00 America/New_York' then 1 else rate.tickets end,
    case when e.created_at >= timestamptz '2026-11-25 10:30:00 America/New_York' then 15 else rate.cents end,
    e.created_at
from ship_events e
cross join lateral (
    select greatest(4, coalesce(max(c.tickets_per_review), 0)) as tickets,
        greatest(60, coalesce(max(c.cents_per_review), 0)) as cents
    from review_crunch_periods c
    where e.created_at >= c.starts_at and e.created_at < c.ends_at
) rate
where e.kind in ('approval', 'rejection', 'fraud_pass', 'final_approval', 'sent_back')
    and not e.redo and e.actor_id is not null;

-- Bonuses and the multiplier count from here on: days and weeks this falls
-- in count whole.
alter table review_settings add column bonuses_from timestamptz not null default now();

-- Bonus tickets: 3 for 3 reviews in a day, 8 for 10 in a week (Eastern;
-- a soft reject is a quarter of a review). Once per reviewer per period.
-- They go straight onto the reviewer's tickets, whatever they're paid in.
create table review_bonuses (
    id bigint generated always as identity primary key,
    reviewer_id bigint not null references users (id),
    kind text not null check (kind in ('daily', 'weekly')),
    period date not null, -- the Eastern day, or the week's Monday
    tickets integer not null check (tickets > 0),
    ledger_id bigint not null unique references stamp_ledger (id),
    created_at timestamptz not null default now(),
    unique (reviewer_id, kind, period)
);

alter table stamp_ledger
    drop constraint stamp_ledger_positive_kinds,
    add constraint stamp_ledger_positive_kinds
        check (kind not in ('payout', 'refund', 'bonus', 'restore', 'review_bonus') or amount > 0);

-- +goose Down
alter table stamp_ledger
    drop constraint stamp_ledger_positive_kinds,
    add constraint stamp_ledger_positive_kinds
        check (kind not in ('payout', 'refund', 'bonus', 'restore') or amount > 0);
drop table review_bonuses;
alter table review_settings drop column bonuses_from;
drop table review_pay;
