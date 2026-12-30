-- Robert (Primary Reviews), Hack Club's Fraud Squad (api/robert.go).

-- name: QueueRobertProjects :exec
-- Every software ship at the fraud check gets a row, to go to Robert. A ship
-- back at the fraud check after being sent back already has one; if it was
-- closed when the ship was decided, and that was undone, it's opened again.
-- Hardware ships never go: the Fraud Squad doesn't take hardware, so they
-- have a fraud queue of their own (stages.go).
insert into robert_projects (submission_id)
select s.id from submissions s join projects p on p.id = s.project_id
where s.status = 'fraud_check' and not p.hardware
on conflict (submission_id) do update set closed_at = null, check_at = now()
where robert_projects.closed_at is not null;

-- name: ListRobertProjectsToSend :many
-- Ships at the fraud check that Robert doesn't have, and can, due a try.
select r.submission_id from robert_projects r
join submissions s on s.id = r.submission_id
where s.status = 'fraud_check' and r.project_id is null and r.skipped is null and r.check_at <= now()
order by r.check_at, r.submission_id
limit $1;

-- name: ListRobertProjectsToCheck :many
-- Ships Robert has that are due a look: a webhook said something changed, or
-- it's been a while.
select submission_id, project_id::text as project_id from robert_projects
where project_id is not null and closed_at is null and check_at <= now()
order by check_at, submission_id
limit $1;

-- name: GetRobertProject :one
select * from robert_projects where submission_id = $1;

-- name: GetRobertProjectByRobertID :one
select * from robert_projects where project_id = $1;

-- name: LockRobertProject :one
select * from robert_projects where submission_id = $1 for update;

-- name: SetRobertProjectSent :exec
-- Robert has it now, as project_id.
update robert_projects set
    project_id = $2, state = $3, trust_score = null, note = null, deflate_seconds = null,
    reviewed_at = null, acted_on = null, error = null, attempts = 0, outcome_sent_at = null, closed_at = null,
    check_at = now() + interval '15 minutes'
where submission_id = $1;

-- name: SetRobertProjectSkipped :exec
-- It can't go to Robert: Crossroads' own fraud reviewers have it.
update robert_projects set skipped = $2, error = null where submission_id = $1;

-- name: SetRobertProjectFailed :exec
-- Something went wrong talking to Robert about it: try again in a while,
-- longer each time, up to an hour.
update robert_projects set
    error = $2, attempts = attempts + 1,
    check_at = now() + least(interval '1 minute' * power(2, attempts), interval '1 hour')
where submission_id = $1;

-- name: SaveRobertProject :exec
-- What Robert says of it now, and what Crossroads has acted on.
update robert_projects set
    state = $2, trust_score = $3, note = $4, deflate_seconds = $5, reviewed_at = $6, acted_on = $7
where submission_id = $1;

-- name: SetRobertProjectChecked :exec
-- Read and dealt with: look again at check_at, or never, once it's closed.
update robert_projects set
    error = null, attempts = 0, check_at = $2,
    closed_at = case when sqlc.arg(closed)::boolean then now() end
where submission_id = $1;

-- name: SetRobertOutcomeSent :exec
update robert_projects set state = 'decided', outcome_sent_at = now() where submission_id = $1;

-- name: SetRobertProjectWithdrawn :exec
-- Taken back from Robert before anyone there looked at it. If the ship comes
-- back to the fraud check, it's sent again.
update robert_projects set
    project_id = null, state = null, trust_score = null, note = null, deflate_seconds = null,
    reviewed_at = null, acted_on = null, error = null, attempts = 0, check_at = now(),
    closed_at = case when sqlc.arg(closed)::boolean then now() end
where submission_id = $1;

-- name: CheckRobertShipSoon :exec
-- A ship Robert has was just decided on Crossroads: tell Robert soon.
update robert_projects set check_at = now() where submission_id = $1 and project_id is not null;

-- name: CheckRobertProjectNow :execrows
-- A webhook said Robert decided something about it.
update robert_projects set check_at = now(), closed_at = null where project_id = $1;

-- name: LatestShipEventOfKind :one
select * from ship_events where submission_id = $1 and kind = $2 order by id desc limit 1;
