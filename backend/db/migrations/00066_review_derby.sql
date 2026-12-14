-- +goose Up

-- The review derby (api/derby.go). Each week, Monday to Sunday
-- Eastern like the reviewers' dashboard, everyone who's shipped picks one of
-- the reviewers who've opted in. Whoever picked the reviewer with the most
-- reviews that week gets a box; an underdog box if that reviewer hadn't won
-- any of the three derbies before.

-- One row of derby settings, changed by admins. Without a first week
-- the derby is off.
create table derby_settings (
    id boolean primary key default true check (id),
    -- The Monday the first derby week starts. The week before it
    -- seeds the underdogs: its top three count as having won.
    first_week date check (extract(isodow from first_week) = 1),
    -- The box for picking a winner, and for picking a winner who was an underdog.
    box_type_id bigint references box_types (id),
    underdog_box_type_id bigint references box_types (id),
    updated_at timestamptz not null default now(),
    check (first_week is null or (box_type_id is not null and underdog_box_type_id is not null))
);

create trigger derby_settings_set_updated_at before update on derby_settings
    for each row execute function set_updated_at();

insert into derby_settings default values;

-- The reviewers who've opted in: who can be picked, and who's ranked.
-- Superadmins never are, in this table or not.
create table derby_reviewers (
    user_id bigint primary key references users (id),
    opted_in_at timestamptz not null default now(),
    -- The line under their name where people pick, which they write
    -- themselves. Until they have, they're shown one of a few stock ones.
    tagline text not null default '' check (char_length(tagline) <= 60)
);

-- A week whose results are settled, which happens once, when they're
-- revealed: 9:00 AM Eastern the Monday after. seed is the week before the
-- first derby, which nobody picked for.
create table derby_weeks (
    week_start date primary key check (extract(isodow from week_start) = 1),
    seed boolean not null default false,
    settled_at timestamptz not null default now()
);

-- Where each opted-in reviewer finished a settled week. quarters is their
-- reviews as the dashboard counts them, in quarters, less first reviews sent
-- back by the time the week was settled. underdog is whether they'd gone the
-- three weeks before without winning.
create table derby_results (
    week_start date not null references derby_weeks (week_start),
    reviewer_id bigint not null references users (id),
    quarters integer not null check (quarters >= 0),
    rank integer not null check (rank > 0),
    won boolean not null,
    underdog boolean not null,
    primary key (week_start, reviewer_id)
);

-- Who each person picked for a week. One pick a week, and it can't be changed.
create table derby_picks (
    week_start date not null check (extract(isodow from week_start) = 1),
    user_id bigint not null references users (id),
    reviewer_id bigint not null references users (id),
    picked_at timestamptz not null default now(),
    primary key (week_start, user_id),
    check (user_id <> reviewer_id)
);

create index on derby_picks (week_start, reviewer_id);

-- The derby week a box was won in. A box comes from exactly one of a
-- milestone, an admin or a derby, and a derby gives each person
-- one.
alter table boxes add column derby_week date references derby_weeks (week_start);
alter table boxes drop constraint boxes_check;
alter table boxes add constraint boxes_check check (num_nonnulls(milestone_id, granted_by, derby_week) = 1);
create unique index boxes_user_id_derby_week_key on boxes (user_id, derby_week) where derby_week is not null;

-- +goose StatementBegin
create or replace function audit_box_granted() returns trigger language plpgsql as $$
begin
    insert into audit_log (kind, at, actor_id, user_id, details) values (
        'box.granted', new.granted_at, new.granted_by, new.user_id,
        jsonb_build_object(
            'box_id', new.id,
            'box_type_id', new.box_type_id,
            'box_type', (select name from box_types where id = new.box_type_id),
            'source', case when new.milestone_id is not null then 'milestone'
                when new.derby_week is not null then 'derby' else 'admin' end,
            'milestone_id', new.milestone_id,
            'milestone', (select name from milestones where id = new.milestone_id),
            'project_id', new.project_id,
            'project', (select name from projects where id = new.project_id),
            'derby_week', new.derby_week));
    return null;
end;
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
create or replace function audit_box_granted() returns trigger language plpgsql as $$
begin
    insert into audit_log (kind, at, actor_id, user_id, details) values (
        'box.granted', new.granted_at, new.granted_by, new.user_id,
        jsonb_build_object(
            'box_id', new.id,
            'box_type_id', new.box_type_id,
            'box_type', (select name from box_types where id = new.box_type_id),
            'source', case when new.milestone_id is not null then 'milestone' else 'admin' end,
            'milestone_id', new.milestone_id,
            'milestone', (select name from milestones where id = new.milestone_id),
            'project_id', new.project_id,
            'project', (select name from projects where id = new.project_id)));
    return null;
end;
$$;
-- +goose StatementEnd

-- Fails if someone opened a box they won: its stamp can't go back in.
delete from boxes where derby_week is not null and opened_at is null;
drop index boxes_user_id_derby_week_key;
alter table boxes drop constraint boxes_check;
alter table boxes drop column derby_week;
alter table boxes add constraint boxes_check check ((milestone_id is null) <> (granted_by is null));
drop table derby_picks;
drop table derby_results;
drop table derby_weeks;
drop table derby_reviewers;
drop table derby_settings;
