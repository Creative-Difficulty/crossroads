-- +goose Up

-- Robert (Primary Reviews), Hack Club's Fraud Squad on Telescreen. When it's
-- on, every approved ship goes to the fraud check, and each one there is sent
-- to Robert. Its decisions land on the timeline as Robert's (api/robert.go).

-- A decision Robert made, or a note about one. It has no actor: Robert isn't a
-- Crossroads reviewer, so nothing it does is paid or counted as a review.
alter table ship_events add column robert boolean not null default false;
alter table ship_events
    drop constraint ship_events_check,
    add constraint ship_events_actor check ((kind = 'flagged' or robert) = (actor_id is null));

-- Each ship sent to Robert, and what Crossroads knows of it there.
create table robert_projects (
    submission_id bigint primary key references submissions (id),
    -- Robert's id for it. Null until it's sent, and again once it's withdrawn.
    project_id text unique,
    -- Robert's state the last time it was read: awaiting_review,
    -- awaiting_outcome, rejected_fraud or decided.
    state text,
    trust_score integer,
    note text,
    -- The Fraud Squad's "hours to cut", in seconds.
    deflate_seconds integer,
    -- When Robert's review behind state was made. Crossroads has acted on it
    -- (or noted it on the timeline) once acted_on matches it.
    reviewed_at timestamptz,
    acted_on timestamptz,
    -- Why it can't go to Robert at all (no Hackatime projects, no Slack ID),
    -- or why the last try failed.
    skipped text,
    error text,
    attempts integer not null default 0,
    -- When to read it from Robert next. A webhook makes it now.
    check_at timestamptz not null default now(),
    -- When Crossroads gave Robert the ship's outcome.
    outcome_sent_at timestamptz,
    -- When there was nothing more to do with it: the ship was decided, and
    -- Robert's part was over or it was withdrawn. A webhook reopens it.
    closed_at timestamptz,
    created_at timestamptz not null default now()
);

create index robert_projects_to_check on robert_projects (check_at) where closed_at is null;

-- +goose Down
drop table robert_projects;
delete from ship_events where robert;
alter table ship_events
    drop constraint ship_events_actor,
    add constraint ship_events_check check ((kind = 'flagged') = (actor_id is null));
alter table ship_events drop column robert;
