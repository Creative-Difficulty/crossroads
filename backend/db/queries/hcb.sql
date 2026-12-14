-- name: GetHCBSettings :one
select * from hcb_settings;

-- name: LockHCBSettings :one
select * from hcb_settings for update;

-- name: SetHCBConnection :one
update hcb_settings set
    connected_by = $1, connected_at = now(), hcb_user_name = $2,
    access_token = $3, refresh_token = $4, token_expires_at = $5, updated_at = now()
returning *;

-- name: SetHCBTokens :exec
update hcb_settings set access_token = $1, refresh_token = $2, token_expires_at = $3, updated_at = now();

-- name: DisconnectHCB :one
-- Forgets the tokens. Automatic sending goes off with them.
update hcb_settings set
    connected_by = null, connected_at = null, hcb_user_name = null,
    access_token = null, refresh_token = null, token_expires_at = null,
    auto_send = false, updated_at = now()
returning *;

-- name: SetHCBAutoSend :one
update hcb_settings set
    auto_send = sqlc.arg(auto_send), auto_send_by = coalesce(sqlc.narg(auto_send_by), auto_send_by),
    auto_send_stopped = sqlc.narg(auto_send_stopped),
    max_auto_grant_cents = sqlc.arg(max_auto_grant_cents), max_auto_day_cents = sqlc.arg(max_auto_day_cents),
    updated_at = now()
returning *;

-- name: StopHCBAutoSend :exec
update hcb_settings set auto_send = false, auto_send_stopped = $1, updated_at = now() where auto_send;

-- name: ListHCBGrantSettings :many
select * from hcb_grant_settings;

-- name: GetHCBGrantSettings :one
select * from hcb_grant_settings where shop_item_id = $1;

-- name: UpsertHCBGrantSettings :one
insert into hcb_grant_settings (shop_item_id, purpose, merchant_lock, category_lock, keyword_lock,
    invite_message, instructions, expiry_days, one_time_use, pre_authorization_required)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
on conflict (shop_item_id) do update set
    purpose = excluded.purpose, merchant_lock = excluded.merchant_lock, category_lock = excluded.category_lock,
    keyword_lock = excluded.keyword_lock, invite_message = excluded.invite_message,
    instructions = excluded.instructions, expiry_days = excluded.expiry_days,
    one_time_use = excluded.one_time_use, pre_authorization_required = excluded.pre_authorization_required,
    updated_at = now()
returning *;

-- name: LockGrantOrdersToSend :many
-- The orders an admin chose to send as one grant, if they can be: pending
-- grant orders not already on a grant.
select orders.* from orders
join shop_items on shop_items.id = orders.shop_item_id
where orders.id = any(sqlc.arg(ids)::bigint[])
    and orders.status = 'pending' and orders.hcb_grant_id is null
    and shop_items.kind = 'grant' and orders.grant_cents is not null
order by orders.id
for update of orders;

-- name: ListAutoGrantBatches :many
-- What automatic sending would send now: each person's pending grant orders
-- of each item, bought before cutoff, not already on a grant and never on a
-- grant that failed. Oldest first.
select orders.user_id, orders.shop_item_id,
    array_agg(orders.id order by orders.id)::bigint[] as order_ids,
    sum(orders.grant_cents)::bigint as amount_cents
from orders
join shop_items on shop_items.id = orders.shop_item_id
where orders.status = 'pending' and orders.hcb_grant_id is null and not orders.hcb_manual_only
    and shop_items.kind = 'grant' and orders.grant_cents is not null
    and orders.created_at <= sqlc.arg(cutoff)
group by orders.user_id, orders.shop_item_id
order by min(orders.id);

-- name: AutoGrantCentsSince :one
-- What automatic sending has sent, or might have, since then.
select coalesce(sum(amount_cents), 0)::bigint from hcb_grants
where automatic and status <> 'failed' and created_at > $1;

-- name: CreateHCBGrant :one
insert into hcb_grants (user_id, shop_item_id, email, amount_cents, automatic, sent_by)
values ($1, $2, $3, $4, $5, $6)
returning *;

-- name: AttachOrdersToHCBGrant :exec
update orders set hcb_grant_id = sqlc.arg(grant_id) where id = any(sqlc.arg(ids)::bigint[]);

-- name: ListRecordedHCBIDs :many
-- The card grants on HCB that Crossroads already has a grant for.
select hcb_id::text from hcb_grants where hcb_id is not null;

-- name: GetHCBGrant :one
select * from hcb_grants where id = $1;

-- name: FinishHCBGrant :one
update hcb_grants set
    status = sqlc.arg(status)::hcb_grant_status, hcb_id = sqlc.narg(hcb_id), error = sqlc.narg(error),
    resolved_by = sqlc.narg(resolved_by),
    finished_at = case when sqlc.arg(status)::hcb_grant_status in ('sent', 'failed') then now() else finished_at end
where id = sqlc.arg(id) and status in ('sending', 'unknown') -- only ever finished once
returning *;

-- name: FulfillHCBGrantOrders :exec
-- notes go after whatever the order's notes already say.
update orders set status = 'fulfilled',
    notes = case when coalesce(notes, '') = '' then sqlc.arg(notes)::text else notes || E'\n' || sqlc.arg(notes)::text end
where hcb_grant_id = sqlc.arg(grant_id) and status = 'pending';

-- name: ReleaseHCBGrantOrders :exec
-- A grant HCB didn't make lets go of its orders, so an admin can send them
-- again. Automatic sending leaves them alone from then on.
update orders set hcb_grant_id = null, hcb_manual_only = true where hcb_grant_id = $1;

-- name: ListHCBGrants :many
select sqlc.embed(hcb_grants), sqlc.embed(users), shop_items.name as item_name,
    (select array_agg(orders.id order by orders.id) from orders where orders.hcb_grant_id = hcb_grants.id)::bigint[] as order_ids
from hcb_grants
join users on users.id = hcb_grants.user_id
join shop_items on shop_items.id = hcb_grants.shop_item_id
order by hcb_grants.status in ('sending', 'unknown') desc, hcb_grants.id desc
limit 200;

-- name: ListOrderHCBGrants :many
-- The grant each order is on, for the Orders page.
select orders.id as order_id, sqlc.embed(hcb_grants)
from orders join hcb_grants on hcb_grants.id = orders.hcb_grant_id;
