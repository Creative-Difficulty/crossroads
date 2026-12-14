-- +goose Up

-- Grants go out as HCB card grants from the Crossroads org (api/hcbgrants.go):
-- an admin sends each one from the Orders page, or, with automatic sending
-- on, Crossroads sends grant orders a day after they're bought.

-- How a grant item's card grants are set up on HCB. No row, or a column left
-- null, uses HCB's default. Locks are comma-separated, as HCB takes them.
create table hcb_grant_settings (
    shop_item_id bigint primary key references shop_items (id) on delete cascade,
    purpose text check (char_length(purpose) between 1 and 30),
    merchant_lock text,
    category_lock text,
    keyword_lock text,
    invite_message text,
    instructions text,
    expiry_days integer check (expiry_days between 1 and 730), -- HCB allows two years
    one_time_use boolean not null default false,
    pre_authorization_required boolean not null default false,
    updated_at timestamptz not null default now()
);

-- One card grant: one person's pending orders of one grant item, sent
-- together. A grant is written as sending before HCB is asked, so a crash or
-- a timeout leaves a record instead of a grant nobody knows about.
--   sending: HCB is being asked now
--   sent:    HCB made it; its orders are fulfilled
--   failed:  HCB turned it down, so nothing was sent; its orders are back in
--            the queue
--   unknown: the request failed in a way that doesn't say whether HCB made
--            it. An admin checks HCB and says which. HCB has no idempotency
--            keys, so Crossroads never tries again by itself.
create type hcb_grant_status as enum ('sending', 'sent', 'failed', 'unknown');

create table hcb_grants (
    id bigserial primary key,
    user_id bigint not null references users (id),
    shop_item_id bigint not null references shop_items (id),
    email text not null,
    amount_cents integer not null check (amount_cents > 0),
    status hcb_grant_status not null default 'sending',
    hcb_id text unique, -- cdg_..., once HCB says
    error text,
    automatic boolean not null default false,
    -- Who sent it: the admin who clicked, or for automatic ones whoever
    -- switched automatic sending on.
    sent_by bigint not null references users (id),
    created_at timestamptz not null default now(),
    finished_at timestamptz,
    resolved_by bigint references users (id), -- who settled an unknown one
    check ((status = 'sent') = (hcb_id is not null))
);
create index hcb_grants_open on hcb_grants (id) where status in ('sending', 'unknown');

-- The orders a grant was for. Set while it's sending, unknown or sent; a
-- failed grant lets go of its orders so they can be sent again.
alter table orders add column hcb_grant_id bigint references hcb_grants (id);
-- Orders whose grant failed, or was settled as never made, only go out when
-- an admin sends them: automatic sending never tries anything a second time.
alter table orders add column hcb_manual_only boolean not null default false;
create index orders_hcb_grant on orders (hcb_grant_id) where hcb_grant_id is not null;

-- The HCB connection and automatic sending. One row.
create table hcb_settings (
    id boolean primary key default true check (id),
    -- The manager who approved Crossroads on HCB, and their tokens. The
    -- tokens are encrypted with a key from HCB_CLIENT_SECRET, so the
    -- database alone (dashbored's read-only user, a backup) can't spend the
    -- org's money.
    connected_by bigint references users (id),
    connected_at timestamptz,
    hcb_user_name text,
    access_token bytea,
    refresh_token bytea,
    token_expires_at timestamptz,
    -- Automatic sending: grant orders a day old go out by themselves, as
    -- auto_send_by, while they're under both caps. Anything that goes wrong
    -- switches it off and says why in auto_send_stopped.
    auto_send boolean not null default false,
    auto_send_by bigint references users (id),
    auto_send_stopped text,
    max_auto_grant_cents integer not null default 25000 check (max_auto_grant_cents > 0),
    max_auto_day_cents integer not null default 100000 check (max_auto_day_cents > 0),
    updated_at timestamptz not null default now(),
    check (not auto_send or auto_send_by is not null)
);
insert into hcb_settings default values;

-- +goose Down

drop table hcb_settings;
alter table orders drop column hcb_manual_only, drop column hcb_grant_id;
drop table hcb_grants;
drop type hcb_grant_status;
drop table hcb_grant_settings;
