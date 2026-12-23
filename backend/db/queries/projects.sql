-- name: CreateProject :one
insert into projects (user_id, name, description, repo_url, demo_url, screenshot_url, category, hardware, journal_mode)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
returning *;

-- name: GetProject :one
select * from projects where id = $1 and user_id = $2;

-- name: LockProject :one
select * from projects where id = $1 and user_id = $2 for update;

-- name: ListProjects :many
select * from projects where user_id = $1 order by id desc;

-- name: UpdateProject :one
update projects set name = $3, description = $4, repo_url = $5, demo_url = $6, screenshot_url = $7, category = $8, hardware = $9,
    journal_mode = $10, moved_by_reviewer_at = $11
where id = $1 and user_id = $2
returning *;

-- name: SetProjectRepoLanguage :exec
update projects set repo_language = $2 where id = $1;

-- name: SetHardwareCategory :exec
-- A hardware project's category: 'cad' if its repo is only CAD, or null.
update projects set category = sqlc.narg(category) where id = sqlc.arg(id) and hardware;

-- name: ListProjectsWithoutRepoLanguage :many
-- Projects with a ship in review whose repo's language hasn't been asked
-- for yet (or couldn't be), for the review queue's language filter.
select projects.id, projects.repo_url from projects
where projects.repo_language is null and projects.repo_url is not null
    and exists (
        select 1 from submissions
        where submissions.project_id = projects.id and submissions.status in ('pending', 'fraud_check', 'awaiting_hq')
    )
order by projects.id;

-- name: DeleteProject :exec
delete from projects where id = $1 and user_id = $2;

-- name: ListHackatimeLinks :many
select * from project_hackatime_projects where user_id = $1 order by hackatime_project;

-- name: ListProjectHackatimeLinks :many
select hackatime_project from project_hackatime_projects where project_id = $1 order by hackatime_project;

-- name: LinkHackatimeProject :exec
insert into project_hackatime_projects (user_id, hackatime_project, project_id) values ($1, $2, $3);

-- name: UnlinkHackatimeProject :exec
delete from project_hackatime_projects where user_id = $1 and hackatime_project = $2;

-- name: BlockResubmit :exec
-- A hard reject: the project can't be shipped again until an admin allows it.
update projects
set resubmit_blocked_at = now(), resubmit_blocked_by = $2, resubmit_block_reason = $3
where id = $1;

-- name: AllowResubmit :one
update projects
set resubmit_blocked_at = null, resubmit_blocked_by = null, resubmit_block_reason = null
where id = $1 and resubmit_blocked_at is not null
returning *;

-- name: GetAnyProject :one
-- A project by ID, whoever owns it, for HQ and admins.
select * from projects where id = $1;
