-- name: ListSubmissions :many
select * from submissions where project_id = $1 order by id desc;

-- name: ListSubmissionsForUser :many
select submissions.* from submissions
join projects on projects.id = submissions.project_id
where projects.user_id = $1
order by submissions.id desc;

-- name: CreateSubmission :one
insert into submissions (project_id, hackatime_projects, hackatime_seconds, new_seconds, notes_for_reviewers, changes, offering)
values ($1, $2, $3, $4, $5, $6, true)
returning *;

-- name: UpdateSubmissionTime :one
-- Its maker added the time they've tracked since shipping (api/projects.go
-- recount). submitted_at stays, so it keeps its place in the queue.
update submissions set hackatime_seconds = $2, new_seconds = $3, counted_at = now()
where id = $1
returning *;

-- name: ClaimedSecondsForUser :one
-- Time the user has already claimed: everything their submissions in review
-- (at any stage) and approved counted, including time a reviewer didn't
-- accept, and every ship of a hard-rejected project, whose time is forfeit.
select coalesce(sum(submissions.new_seconds), 0)::bigint
from submissions
join projects on projects.id = submissions.project_id
where projects.user_id = $1 and (submissions.status <> 'rejected' or projects.resubmit_blocked_at is not null);
