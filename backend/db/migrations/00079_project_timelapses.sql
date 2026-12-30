-- +goose Up

-- Lapse timelapses a maker linked to their project (api/lapse.go), for the
-- unlisted ones reviewers can't find on their own: Lapse only lists a
-- Hackatime project's public timelapses without a key. Each timelapse backs
-- one project, so the same recording can't be shipped twice. Only the ID is
-- kept; everything else is asked of Lapse when a reviewer opens the ship.
create table project_timelapses (
    lapse_id text primary key,
    project_id bigint not null references projects (id) on delete cascade,
    user_id bigint not null references users (id),
    created_at timestamptz not null default now()
);

create index project_timelapses_project on project_timelapses (project_id);

-- +goose Down
drop table project_timelapses;
