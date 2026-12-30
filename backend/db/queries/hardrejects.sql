-- name: AddHardRejectCheck :exec
insert into hard_reject_checks (ship_event_id, submission_id, verdict, checked_by, checked_at, note, held)
values ($1, $2, $3, $4, $5, $6, $7);

-- name: ListWaitingHardRejects :many
-- Hard rejects nobody has checked yet, the oldest first: ships held at
-- reject_check, and older ones that took effect before checks existed.
select c.ship_event_id, c.submission_id, c.held, c.created_at,
    e.stage, e.message as feedback, e.internal as reason,
    submissions.status, submissions.new_seconds,
    projects.id as project_id, projects.name as project_name,
    owner.id as owner_id, owner.name as owner_name,
    owner.first_name as owner_first_name, owner.last_name as owner_last_name,
    coalesce(reviewer.name, case when e.robert then 'Robert (Hack Club Fraud Squad)' end, '')::text as reviewer_name,
    (select coalesce(-sum(stamp_ledger.amount), 0)
        from stamp_ledger
        join submissions shipped on shipped.id = stamp_ledger.submission_id
        where shipped.project_id = projects.id and stamp_ledger.kind in ('forfeit', 'restore')
    )::bigint as forfeited_stamps,
    exists (
        select 1 from submissions newer
        where newer.project_id = submissions.project_id and newer.id > submissions.id
    ) as shipped_again
from hard_reject_checks c
join ship_events e on e.id = c.ship_event_id
join submissions on submissions.id = c.submission_id
join projects on projects.id = submissions.project_id
join users owner on owner.id = projects.user_id
left join users reviewer on reviewer.id = e.actor_id
where c.verdict is null
order by c.created_at, c.ship_event_id;

-- name: ListOverdueHardRejects :many
-- Held hard rejects nobody has checked since before older_than, the oldest
-- first: they get agreed with by themselves.
select c.submission_id from hard_reject_checks c
join submissions on submissions.id = c.submission_id
where c.verdict is null and c.held and submissions.status = 'reject_check'
    and c.created_at < sqlc.arg(older_than)
order by c.created_at, c.ship_event_id
limit 50;

-- name: CountWaitingHardRejects :one
select count(*) from hard_reject_checks where verdict is null;

-- name: LockWaitingHardReject :one
-- The unchecked hard reject on a ship, if there is one.
select * from hard_reject_checks
where submission_id = $1 and verdict is null
order by ship_event_id desc
limit 1
for update;

-- name: SetHardRejectVerdict :exec
update hard_reject_checks
set verdict = sqlc.arg(verdict), checked_by = sqlc.narg(checked_by), checked_at = now(), note = sqlc.narg(note)
where ship_event_id = sqlc.arg(ship_event_id) and verdict is null;

-- name: SoftenProjectHardRejects :exec
-- The project was let back in: any of its hard rejects that took effect and
-- weren't checked count as softened.
update hard_reject_checks c
set verdict = 'softened', checked_by = sqlc.narg(checked_by), checked_at = now(), note = 'The project was let back in.'
from submissions s
where s.id = c.submission_id and s.project_id = sqlc.arg(project_id) and s.status = 'rejected' and c.verdict is null;

-- name: RequeueSubmissionHardRejects :exec
-- The ship went back in the queue: its unchecked hard reject counts as
-- requeued.
update hard_reject_checks
set verdict = 'requeued', checked_by = sqlc.narg(checked_by), checked_at = now(), note = sqlc.narg(note)
where submission_id = sqlc.arg(submission_id) and verdict is null;

-- name: GetShipEvent :one
select * from ship_events where id = $1;
