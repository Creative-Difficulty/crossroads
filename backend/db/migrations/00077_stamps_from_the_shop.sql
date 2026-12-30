-- +goose Up

-- A shop item can come with a special stamp: buying it gives the buyer one,
-- one per order. The stamp remembers the order it came with, which is its
-- source, like a box, an admin or a claim link. It waits to be seen on Home
-- like an admin's gift.
alter table shop_items
    add column special_stamp_type_id bigint references special_stamp_types (id) on delete set null;
alter table special_stamps
    add column bought_with_order_id bigint unique references orders (id),
    drop constraint special_stamps_source,
    add constraint special_stamps_source
        check (num_nonnulls(box_id, granted_by, bought_with_order_id) + claimed::int = 1);

-- The audit log says where it came from: a 'shop' source names the order and
-- the item.
-- +goose StatementBegin
create or replace function audit_special_stamp_issued() returns trigger language plpgsql as $$
declare
    stamp_type special_stamp_types;
    box boxes;
    box_type_name text;
    milestone_name text;
    item_name text;
begin
    select * into stamp_type from special_stamp_types where id = new.special_stamp_type_id;
    if new.box_id is not null then
        select * into box from boxes where id = new.box_id;
        select name into box_type_name from box_types where id = box.box_type_id;
        select name into milestone_name from milestones where id = box.milestone_id;
    end if;
    if new.bought_with_order_id is not null then
        select shop_items.name into item_name from orders
        join shop_items on shop_items.id = orders.shop_item_id
        where orders.id = new.bought_with_order_id;
    end if;
    insert into audit_log (kind, at, actor_id, user_id, details) values (
        'special_stamp.issued', new.acquired_at,
        -- The admin who gave it, or the person who opened the box, used the
        -- claim link or bought the item.
        coalesce(new.granted_by, new.user_id), new.user_id,
        jsonb_build_object(
            'special_stamp_id', new.id,
            'special_stamp_type_id', stamp_type.id,
            'special_stamp_type', stamp_type.name,
            'rarity', stamp_type.rarity,
            'source', case when new.box_id is not null then 'box' when new.claimed then 'claim'
                when new.bought_with_order_id is not null then 'shop' else 'admin' end,
            'box_id', new.box_id,
            'box_type_id', box.box_type_id,
            'box_type', box_type_name,
            -- How they got the box: a milestone, or null for an admin's gift.
            'box_milestone', milestone_name,
            'box_granted_by', box.granted_by,
            'order_id', new.bought_with_order_id,
            'item', item_name));
    return null;
end;
$$;
-- +goose StatementEnd

-- The Nothing stamp, for buying Nothing. The picture is served by the
-- platform (platform/static/stamps).
insert into special_stamp_types (name, description, image_url, rarity, effect)
values ('Nothing', 'You bought Nothing, and got this to prove it.', '/stamps/nothing.webp', 'rare', 'none');

-- Only 40 more are for sale; when they're gone it shows as sold out.
update shop_items set special_stamp_type_id = (select max(id) from special_stamp_types where name = 'Nothing'), stock = 40
where lower(trim(name)) = 'nothing';

-- Everyone who already bought it gets theirs, one per order that wasn't
-- cancelled, waiting on Home.
insert into special_stamps (user_id, special_stamp_type_id, bought_with_order_id, acquired_at, seen_at)
select orders.user_id, shop_items.special_stamp_type_id, orders.id, now(), null
from orders
join shop_items on shop_items.id = orders.shop_item_id
where shop_items.special_stamp_type_id is not null and orders.status <> 'cancelled'
order by orders.id;

update special_stamp_types set issued_count = issued_count + (
    select count(*) from special_stamps
    where special_stamps.special_stamp_type_id = special_stamp_types.id and special_stamps.bought_with_order_id is not null)
where name = 'Nothing';

-- +goose Down

delete from special_stamps where bought_with_order_id is not null;
delete from special_stamp_types where name = 'Nothing' and image_url = '/stamps/nothing.webp'
    and not exists (select 1 from special_stamps where special_stamps.special_stamp_type_id = special_stamp_types.id)
    and not exists (select 1 from box_drops where box_drops.special_stamp_type_id = special_stamp_types.id);

-- +goose StatementBegin
create or replace function audit_special_stamp_issued() returns trigger language plpgsql as $$
declare
    stamp_type special_stamp_types;
    box boxes;
    box_type_name text;
    milestone_name text;
begin
    select * into stamp_type from special_stamp_types where id = new.special_stamp_type_id;
    if new.box_id is not null then
        select * into box from boxes where id = new.box_id;
        select name into box_type_name from box_types where id = box.box_type_id;
        select name into milestone_name from milestones where id = box.milestone_id;
    end if;
    insert into audit_log (kind, at, actor_id, user_id, details) values (
        'special_stamp.issued', new.acquired_at,
        -- The admin who gave it, or the person who opened the box or used the
        -- claim link.
        coalesce(new.granted_by, new.user_id), new.user_id,
        jsonb_build_object(
            'special_stamp_id', new.id,
            'special_stamp_type_id', stamp_type.id,
            'special_stamp_type', stamp_type.name,
            'rarity', stamp_type.rarity,
            'source', case when new.box_id is not null then 'box' when new.claimed then 'claim' else 'admin' end,
            'box_id', new.box_id,
            'box_type_id', box.box_type_id,
            'box_type', box_type_name,
            -- How they got the box: a milestone, or null for an admin's gift.
            'box_milestone', milestone_name,
            'box_granted_by', box.granted_by));
    return null;
end;
$$;
-- +goose StatementEnd

alter table special_stamps
    drop constraint special_stamps_source,
    add constraint special_stamps_source
        check (num_nonnulls(box_id, granted_by) + claimed::int = 1),
    drop column bought_with_order_id;
alter table shop_items drop column special_stamp_type_id;
