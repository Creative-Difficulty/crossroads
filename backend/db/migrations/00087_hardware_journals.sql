-- +goose Up

-- Hardware journals and project kinds. planning/INTERNALS.md, "Project kinds",
-- explains them; projectkind is the only Go code that changes a project's
-- kind, and the triggers at the end hold the rules whatever code writes.

-- Journal entries, written on Crossroads. Each claims its time once:
-- submission_id is the ship that claimed it, and it's claimed for good unless
-- that ship was rejected (and the project wasn't hard-rejected, which forfeits
-- its time). A claimed entry can't be changed.
create table journal_entries (
    id bigint generated always as identity primary key,
    project_id bigint not null references projects (id) on delete cascade,
    title text not null,
    body text not null, -- Markdown
    seconds integer not null check (seconds >= 0 and seconds <= 36000), -- the time it claims, at most 10 hours
    submission_id bigint references submissions (id),
    created_at timestamptz not null default now()
);
create index on journal_entries (project_id);
create index on journal_entries (submission_id);

-- What Crossroads tells a maker on a ship's timeline as something happens,
-- like what a reviewer's move meant: not a person's comment.
alter type ship_event_kind add value if not exists 'note';

-- When a reviewer last moved it between software and hardware. Its maker
-- can't move it back.
alter table projects add column moved_by_reviewer_at timestamptz;

-- How a hardware project tracks its time: 'crossroads' (journal entries on
-- Crossroads), 'journal_md' (the JOURNAL.md in its repo) or 'hackatime' (Lapse
-- / Hackatime: its linked Hackatime projects, like software). null is a
-- software project that hasn't chosen, or one a reviewer moved to hardware
-- whose maker hasn't picked yet. Its maker can switch it until
-- journal_mode_fixed_at, which the triggers set. Until now, hardware makers
-- were told to keep a JOURNAL.md, so existing hardware projects are in that
-- mode, for good (from_before_journals).
alter table projects add column journal_mode text check (journal_mode in ('crossroads', 'journal_md', 'hackatime'));
alter table projects add column from_before_journals boolean not null default false;
alter table projects add column journal_mode_fixed_at timestamptz;
update projects set journal_mode = 'journal_md', from_before_journals = true, journal_mode_fixed_at = now() where hardware;
alter table projects add constraint projects_hardware_has_journal_mode check (not hardware or journal_mode is not null or moved_by_reviewer_at is not null);

-- A ship that claimed journal time instead of Hackatime time. A JOURNAL.md
-- ship pins the repo and commit reviewers read it at (api/journalmd.go).
-- legacy_hackatime_seconds is the Hackatime time from before this migration
-- that it carries over (projectkind.LegacyHackatime).
alter table submissions
    add column journal boolean not null default false,
    add column journal_repo text, -- https://github.com/<owner>/<repo>
    add column journal_commit text,
    add column legacy_hackatime_seconds integer,
    add check ((journal_repo is null) = (journal_commit is null)),
    add check (legacy_hackatime_seconds is null or journal_commit is not null),
    -- A JOURNAL.md ship (a pinned commit) is a journal ship, never a Hackatime one.
    add check (journal or journal_commit is null);
create index on submissions (journal_commit) where journal_commit is not null;

-- Projects:
--  - the type and the category are fixed once a ship has been approved (and
--    wasn't rejected after), or the project was hard-rejected;
--  - its maker can't move it between software and hardware once it's
--    committed to one: it has Hackatime projects linked, it's in JOURNAL.md
--    mode, it has journal entries, or a reviewer moved it. Only a reviewer
--    can then (setting moved_by_reviewer_at);
--  - the journal mode only changes while the project isn't committed to it
--    (journal_mode_fixed_at, which is never unset), and never back to none.
--    Picking Lapse / Hackatime with Hackatime projects linked commits it, as
--    they count from then;
--  - a project with journal entries only ever keeps its journal on Crossroads.
-- +goose StatementBegin
create function projects_kind_rules() returns trigger language plpgsql as $$
begin
    if (new.hardware is distinct from old.hardware or new.category is distinct from old.category)
        and (exists (select 1 from submissions where project_id = new.id and status <> 'rejected' and approved_seconds is not null)
            or (old.resubmit_blocked_at is not null and exists (select 1 from submissions where project_id = new.id))) then
        raise exception 'project % already has an approved ship, so its type and category are fixed', new.id
            using errcode = 'check_violation', constraint = 'projects_kind_fixed';
    end if;
    if new.hardware is distinct from old.hardware and new.moved_by_reviewer_at is not distinct from old.moved_by_reviewer_at
        and (old.moved_by_reviewer_at is not null or (old.hardware and old.journal_mode = 'journal_md')
            or exists (select 1 from journal_entries where project_id = new.id)
            or exists (select 1 from project_hackatime_projects where project_id = new.id)) then
        raise exception 'only a reviewer can move project % between software and hardware now', new.id
            using errcode = 'check_violation', constraint = 'projects_maker_kind_locked';
    end if;
    if (old.journal_mode is not null and new.journal_mode is distinct from old.journal_mode
            and (new.journal_mode is null or old.journal_mode_fixed_at is not null))
        or (old.journal_mode_fixed_at is not null and new.journal_mode_fixed_at is distinct from old.journal_mode_fixed_at) then
        raise exception 'project % is committed to its journal mode, which can''t change now', new.id
            using errcode = 'check_violation', constraint = 'projects_journal_mode_fixed';
    end if;
    if new.journal_mode <> 'crossroads' and exists (select 1 from journal_entries where project_id = new.id) then
        raise exception 'project % has journal entries on Crossroads, so it can''t track its time another way', new.id
            using errcode = 'check_violation', constraint = 'projects_never_both_journals';
    end if;
    if new.journal_mode_fixed_at is null and new.hardware and new.journal_mode = 'hackatime'
        and exists (select 1 from project_hackatime_projects where project_id = new.id) then
        new.journal_mode_fixed_at := now();
    end if;
    return new;
end $$;
-- +goose StatementEnd
create trigger projects_kind_rules before update on projects
for each row execute function projects_kind_rules();

-- A hardware project's first journal entry, linked Hackatime project or ship
-- commits it to its journal mode (the triggers below only let those be made
-- in its mode).
-- +goose StatementBegin
create function projects_fix_journal_mode() returns trigger language plpgsql as $$
begin
    update projects set journal_mode_fixed_at = now()
    where id = new.project_id and hardware and journal_mode is not null and journal_mode_fixed_at is null;
    return new;
end $$;
-- +goose StatementEnd
create trigger journal_entries_fix_journal_mode after insert on journal_entries
for each row execute function projects_fix_journal_mode();
create trigger hackatime_links_fix_journal_mode after insert on project_hackatime_projects
for each row execute function projects_fix_journal_mode();
create trigger submissions_fix_journal_mode after insert on submissions
for each row execute function projects_fix_journal_mode();

-- Hackatime links: only added where its time comes from Hackatime, software
-- or Lapse / Hackatime. Another hardware project's links (it had them before
-- journals, or it was moved to hardware) stay, and count for nothing unless
-- it's software again, or its maker picks Lapse / Hackatime after a move.
-- +goose StatementBegin
create function hackatime_links_software_only() returns trigger language plpgsql as $$
begin
    if (select hardware and journal_mode is distinct from 'hackatime' from projects where id = new.project_id) then
        raise exception 'project %''s time doesn''t come from Hackatime, so no Hackatime projects can be linked to it', new.project_id
            using errcode = 'check_violation', constraint = 'project_hackatime_projects_software_only';
    end if;
    return new;
end $$;
-- +goose StatementEnd
create trigger hackatime_links_software_only before insert or update on project_hackatime_projects
for each row execute function hackatime_links_software_only();

-- Journal entries: written, changed and deleted only on a hardware project
-- with its journal on Crossroads. Anywhere else they're kept read-only. (Ships
-- claiming them still can; so can deleting the project.)
-- +goose StatementBegin
create function journal_entries_on_platform_only() returns trigger language plpgsql as $$
declare
    p projects;
begin
    select * into p from projects where id = coalesce(new.project_id, old.project_id);
    if found and not (p.hardware and p.journal_mode is not distinct from 'crossroads') then
        raise exception 'project % doesn''t keep its journal on Crossroads, so its entries are read-only', p.id
            using errcode = 'check_violation', constraint = 'journal_entries_on_platform_only';
    end if;
    if tg_op = 'DELETE' then
        return old;
    end if;
    return new;
end $$;
-- +goose StatementEnd
create trigger journal_entries_on_platform_only before insert or delete or update of title, body, seconds, project_id on journal_entries
for each row execute function journal_entries_on_platform_only();

-- Ships: each claims time from where its project's comes from (journal
-- entries, a pinned JOURNAL.md commit, or Hackatime for software and Lapse /
-- Hackatime), and a rejected one only goes back in review if its project's
-- time still comes from there. A project a reviewer moved to hardware makes
-- none until its maker picks. A ship waiting for review when a reviewer
-- moves its project moves with it, and is reviewed with the hours it claimed.
-- +goose StatementBegin
create function submissions_match_kind() returns trigger language plpgsql as $$
declare
    p projects;
begin
    if tg_op = 'UPDATE' and not (old.status = 'rejected' and new.status <> 'rejected') then
        return new;
    end if;
    select * into p from projects where id = new.project_id;
    if (case when p.hardware then p.journal_mode else 'hackatime' end) is distinct from
        (case when new.journal_commit is not null then 'journal_md' when new.journal then 'crossroads' else 'hackatime' end) then
        raise exception 'ship % isn''t the kind its project is now', new.id
            using errcode = 'check_violation', constraint = 'submissions_match_kind';
    end if;
    return new;
end $$;
-- +goose StatementEnd
create trigger submissions_match_kind before insert or update of status on submissions
for each row execute function submissions_match_kind();

-- +goose Down
drop trigger submissions_match_kind on submissions;
drop function submissions_match_kind();
drop trigger journal_entries_on_platform_only on journal_entries;
drop function journal_entries_on_platform_only();
drop trigger hackatime_links_software_only on project_hackatime_projects;
drop function hackatime_links_software_only();
drop trigger submissions_fix_journal_mode on submissions;
drop trigger hackatime_links_fix_journal_mode on project_hackatime_projects;
drop trigger journal_entries_fix_journal_mode on journal_entries;
drop function projects_fix_journal_mode();
drop trigger projects_kind_rules on projects;
drop function projects_kind_rules();
alter table submissions drop column journal, drop column journal_repo, drop column journal_commit, drop column legacy_hackatime_seconds;
alter table projects drop constraint projects_hardware_has_journal_mode, drop column journal_mode, drop column from_before_journals, drop column journal_mode_fixed_at, drop column moved_by_reviewer_at;
drop table journal_entries;
