-- +goose Up

-- Reviewer compensation (api/compensation.go). A review's worth is worked
-- out from the review itself: 4 tickets or 60 cents, or a crunch period's
-- rate; a soft reject 1 ticket or 15 cents (from Nov 25, 2026 at 10:30 AM
-- Eastern; before then it was a full review); a hard reject a full review
-- once HQ or an admin upholds it (migration 46). A reviewer's first 10
-- reviews are a trial, worth 45 tickets together, once an admin has looked
-- them over. What each review was paid is kept with it, so changing a rate
-- or a crunch period only changes what's still unpaid.

-- How each reviewer is paid. A row only once there's something to say.
create table reviewer_pay_profiles (
    user_id bigint primary key references users (id),
    -- What they asked for. Dollars only count once usd_enabled.
    method text not null default 'tickets' check (method in ('tickets', 'usd')),
    -- Set up as a contractor, who can be paid in dollars (superadmins).
    usd_enabled boolean not null default false,
    -- An admin looked over their trial reviews.
    trial_passed_at timestamptz,
    trial_passed_by bigint references users (id), -- null: passed by this migration
    updated_at timestamptz not null default now()
);

-- Everyone with more than 10 reviews now has passed the trial.
insert into reviewer_pay_profiles (user_id, trial_passed_at)
select e.actor_id, now()
from ship_events e
where e.kind in ('approval', 'rejection', 'fraud_pass', 'final_approval', 'sent_back')
    and not e.redo and e.actor_id is not null
group by e.actor_id
having count(*) > 10;

-- Times a review pays more. Where two overlap, the higher rate wins.
create table review_crunch_periods (
    id bigint generated always as identity primary key,
    name text not null check (length(name) between 1 and 200),
    starts_at timestamptz not null,
    ends_at timestamptz not null,
    tickets_per_review integer not null check (tickets_per_review between 1 and 1000),
    cents_per_review integer not null check (cents_per_review between 1 and 100000),
    created_by bigint references users (id),
    created_at timestamptz not null default now(),
    check (ends_at > starts_at)
);

-- The one there's been: Monday Nov 16, 2026 at 4 PM to Friday Nov 20 at 10 AM
-- Eastern, 5 tickets or 75 cents a review.
insert into review_crunch_periods (name, starts_at, ends_at, tickets_per_review, cents_per_review)
values ('Launch crunch', timestamptz '2026-11-16 16:00:00 America/New_York', timestamptz '2026-11-20 10:00:00 America/New_York', 5, 75);

-- Paying for reviews that weren't all at one rate, and paying automatically.
alter table review_payments
    alter column rate drop not null,     -- null: the reviews it covers weren't all one rate
    alter column paid_by drop not null,  -- null: paid automatically
    drop constraint review_payments_check,
    add constraint review_payments_rate_matches check (rate is null or amount = reviews * rate),
    add column trial boolean not null default false; -- the 45 tickets for the first 10 reviews
-- What each review was paid: tickets or US cents, as its payment's currency.
-- Null for the trial's reviews and for payments from before this.
alter table review_payment_events add column amount integer check (amount >= 0);

-- Dollar invoices. A contractor makes one for everything they're owed; its
-- reviews and their amounts are fixed then, and no other invoice can take
-- them unless it's canceled. A superadmin marks it paid, which pays its
-- reviews (review_payments, currency usd).
create table review_invoices (
    id bigint generated always as identity primary key,
    reviewer_id bigint not null references users (id),
    cents integer not null check (cents > 0),
    reviews integer not null check (reviews > 0),
    first_day date not null, -- Eastern
    last_day date not null,
    created_at timestamptz not null default now(),
    canceled_at timestamptz,
    canceled_by bigint references users (id),
    payment_id bigint unique references review_payments (id),
    check (canceled_at is null or payment_id is null)
);

create index on review_invoices (reviewer_id);

create table review_invoice_events (
    invoice_id bigint not null references review_invoices (id),
    ship_event_id bigint not null references ship_events (id),
    cents integer not null check (cents >= 0),
    soft_reject boolean not null,
    primary key (invoice_id, ship_event_id)
);

create index on review_invoice_events (ship_event_id);

-- Paying tickets automatically, for the days that are over (superadmins).
-- The tickets are an adjustment by whoever switched it on, which every
-- adjustment needs (migration 43); their own reviews wait for someone else.
alter table review_settings
    add column auto_pay_review_tickets boolean not null default false,
    add column auto_pay_review_tickets_by bigint references users (id),
    add constraint review_settings_auto_pay_by check (not auto_pay_review_tickets or auto_pay_review_tickets_by is not null);

-- +goose Down
alter table review_settings drop column auto_pay_review_tickets, drop column auto_pay_review_tickets_by;
drop table review_invoice_events;
drop table review_invoices;
alter table review_payment_events drop column amount;
-- Fails if a payment has no rate or no payer: those can't go back.
alter table review_payments
    drop column trial,
    drop constraint review_payments_rate_matches,
    add constraint review_payments_check check (amount = reviews * rate),
    alter column paid_by set not null,
    alter column rate set not null;
drop table review_crunch_periods;
drop table reviewer_pay_profiles;
