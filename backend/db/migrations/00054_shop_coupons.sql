-- +goose Up

-- Coupons: special stamps that go on shop items instead of projects. Stuck
-- on an item, one takes 10% off the next time its owner buys that item, and
-- the order uses it up (api/coupons.go). Until then it can be peeled off and
-- stuck somewhere else.
alter type special_stamp_effect add value if not exists 'shop_discount';

-- Whether discount stamps go on an item, which admins untick for anything
-- they shouldn't. Never the rail pass or its price lock, whatever this says.
-- Not the travel stipend, from the start.
alter table shop_items add column takes_coupons boolean not null default true;
update shop_items set takes_coupons = false where kind = 'stipend' and name ilike 'travel stipend%';

alter table special_stamps
    -- The item it's stuck on, which only its owner sees. It stays set once an
    -- order uses the stamp, to say what it was used on.
    add column shop_item_id bigint references shop_items (id) on delete set null,
    -- The order that used it up. Cancelling the order puts it back in the box.
    add column order_id bigint unique references orders (id),
    add constraint special_stamps_one_place check (project_id is null or shop_item_id is null),
    add constraint special_stamps_used_on_item check (order_id is null or shop_item_id is not null);

-- One unused coupon per item per person, so they don't stack.
create unique index special_stamps_one_coupon on special_stamps (user_id, shop_item_id) where order_id is null;

-- +goose StatementBegin
create function audit_coupon_used() returns trigger language plpgsql as $$
begin
    insert into audit_log (kind, actor_id, user_id, details)
    select 'special_stamp.used', new.user_id, new.user_id, jsonb_build_object(
        'special_stamp_id', new.id,
        'special_stamp_type_id', special_stamp_types.id,
        'special_stamp_type', special_stamp_types.name,
        'effect', special_stamp_types.effect,
        'order_id', new.order_id,
        'shop_item_id', shop_items.id,
        'item', shop_items.name)
    from special_stamp_types, shop_items
    where special_stamp_types.id = new.special_stamp_type_id and shop_items.id = new.shop_item_id;
    return null;
end;
$$;
-- +goose StatementEnd

create trigger special_stamps_audit_coupon after update of order_id on special_stamps
    for each row when (old.order_id is null and new.order_id is not null)
    execute function audit_coupon_used();

-- +goose Down

drop trigger special_stamps_audit_coupon on special_stamps;
drop function audit_coupon_used;
drop index special_stamps_one_coupon;
alter table special_stamps
    drop constraint special_stamps_used_on_item,
    drop constraint special_stamps_one_place,
    drop column order_id,
    drop column shop_item_id;
alter table shop_items drop column takes_coupons;
-- Enum values can't be dropped in Postgres; 'shop_discount' stays.
