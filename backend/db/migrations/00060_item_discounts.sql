-- +goose Up

-- An item's own discount: a percent off that admins put on it, and take off
-- again, without touching price, which stays what it costs at full price
-- (api/sale.go). discount_ends_at is when it stops by itself; null leaves it
-- on until an admin takes it off. Never on the rail pass, its price lock or
-- a grant, whose prices are worked out their own ways.
alter table shop_items
    add column discount_percent integer check (discount_percent between 1 and 99),
    add column discount_ends_at timestamptz,
    add constraint shop_items_discount_ends check (discount_ends_at is null or discount_percent is not null);

-- shop_item.changed (migration 41) says when a discount changes too.
-- +goose StatementBegin
create or replace function audit_shop_item_change() returns trigger language plpgsql as $$
declare
    changes jsonb := '{}';
begin
    if old.price is distinct from new.price then
        changes := changes || jsonb_build_object('price', jsonb_build_object('from', old.price, 'to', new.price));
    end if;
    if old.discount_percent is distinct from new.discount_percent or old.discount_ends_at is distinct from new.discount_ends_at then
        changes := changes || jsonb_build_object('discount', jsonb_build_object(
            'from', jsonb_build_object('percent', old.discount_percent, 'ends_at', old.discount_ends_at),
            'to', jsonb_build_object('percent', new.discount_percent, 'ends_at', new.discount_ends_at)));
    end if;
    if old.active is distinct from new.active then
        changes := changes || jsonb_build_object('active', jsonb_build_object('from', old.active, 'to', new.active));
    end if;
    if old.region_rule is distinct from new.region_rule or old.region_countries is distinct from new.region_countries then
        changes := changes || jsonb_build_object('regions', jsonb_build_object(
            'from', jsonb_build_object('rule', old.region_rule, 'countries', to_jsonb(old.region_countries)),
            'to', jsonb_build_object('rule', new.region_rule, 'countries', to_jsonb(new.region_countries))));
    end if;
    if old.name is distinct from new.name then
        changes := changes || jsonb_build_object('name', jsonb_build_object('from', old.name, 'to', new.name));
    end if;
    if old.emporium is distinct from new.emporium then
        changes := changes || jsonb_build_object('emporium', jsonb_build_object('from', old.emporium, 'to', new.emporium));
    end if;
    if old.stipend_cents is distinct from new.stipend_cents then
        changes := changes || jsonb_build_object('stipend_cents', jsonb_build_object('from', old.stipend_cents, 'to', new.stipend_cents));
    end if;
    if old.grant_cents is distinct from new.grant_cents then
        changes := changes || jsonb_build_object('grant_cents', jsonb_build_object('from', old.grant_cents, 'to', new.grant_cents));
    end if;
    if old.grant_cents_per_hour is distinct from new.grant_cents_per_hour then
        changes := changes || jsonb_build_object('grant_cents_per_hour', jsonb_build_object('from', old.grant_cents_per_hour, 'to', new.grant_cents_per_hour));
    end if;
    if old.max_per_user is distinct from new.max_per_user then
        changes := changes || jsonb_build_object('max_per_user', jsonb_build_object('from', old.max_per_user, 'to', new.max_per_user));
    end if;
    if changes <> '{}' then
        insert into audit_log (kind, details) values (
            'shop_item.changed', jsonb_build_object('item_id', new.id, 'item', new.name, 'changes', changes));
    end if;
    return null;
end;
$$;
-- +goose StatementEnd

-- +goose Down

-- +goose StatementBegin
create or replace function audit_shop_item_change() returns trigger language plpgsql as $$
declare
    changes jsonb := '{}';
begin
    if old.price is distinct from new.price then
        changes := changes || jsonb_build_object('price', jsonb_build_object('from', old.price, 'to', new.price));
    end if;
    if old.active is distinct from new.active then
        changes := changes || jsonb_build_object('active', jsonb_build_object('from', old.active, 'to', new.active));
    end if;
    if old.region_rule is distinct from new.region_rule or old.region_countries is distinct from new.region_countries then
        changes := changes || jsonb_build_object('regions', jsonb_build_object(
            'from', jsonb_build_object('rule', old.region_rule, 'countries', to_jsonb(old.region_countries)),
            'to', jsonb_build_object('rule', new.region_rule, 'countries', to_jsonb(new.region_countries))));
    end if;
    if old.name is distinct from new.name then
        changes := changes || jsonb_build_object('name', jsonb_build_object('from', old.name, 'to', new.name));
    end if;
    if old.emporium is distinct from new.emporium then
        changes := changes || jsonb_build_object('emporium', jsonb_build_object('from', old.emporium, 'to', new.emporium));
    end if;
    if old.stipend_cents is distinct from new.stipend_cents then
        changes := changes || jsonb_build_object('stipend_cents', jsonb_build_object('from', old.stipend_cents, 'to', new.stipend_cents));
    end if;
    if old.grant_cents is distinct from new.grant_cents then
        changes := changes || jsonb_build_object('grant_cents', jsonb_build_object('from', old.grant_cents, 'to', new.grant_cents));
    end if;
    if old.grant_cents_per_hour is distinct from new.grant_cents_per_hour then
        changes := changes || jsonb_build_object('grant_cents_per_hour', jsonb_build_object('from', old.grant_cents_per_hour, 'to', new.grant_cents_per_hour));
    end if;
    if old.max_per_user is distinct from new.max_per_user then
        changes := changes || jsonb_build_object('max_per_user', jsonb_build_object('from', old.max_per_user, 'to', new.max_per_user));
    end if;
    if changes <> '{}' then
        insert into audit_log (kind, details) values (
            'shop_item.changed', jsonb_build_object('item_id', new.id, 'item', new.name, 'changes', changes));
    end if;
    return null;
end;
$$;
-- +goose StatementEnd

alter table shop_items
    drop constraint shop_items_discount_ends,
    drop column discount_ends_at,
    drop column discount_percent;
