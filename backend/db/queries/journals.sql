-- Journal entries (api/journals.go). An entry is unclaimed while no ship
-- claimed it or the ship that did was rejected; claimed entries are locked.

-- name: ListJournalEntries :many
select sqlc.embed(journal_entries), coalesce(submissions.status <> 'rejected', false)::boolean as claimed
from journal_entries
left join submissions on submissions.id = journal_entries.submission_id
where journal_entries.project_id = $1
order by journal_entries.created_at, journal_entries.id;

-- name: ListSubmissionJournalEntries :many
-- The entries a ship claimed, for reviewers.
select * from journal_entries where submission_id = $1
order by created_at, id;

-- name: LockJournalEntry :one
-- Whether it's claimed.
select coalesce(submissions.status <> 'rejected', false)::boolean as claimed
from journal_entries
left join submissions on submissions.id = journal_entries.submission_id
where journal_entries.id = $1 and journal_entries.project_id = $2
for update of journal_entries;

-- name: CreateJournalEntry :one
insert into journal_entries (project_id, title, body, seconds)
values ($1, $2, $3, $4)
returning *;

-- name: UpdateJournalEntry :one
-- Only unclaimed entries are changed. One a rejected ship claimed lets go of
-- it, so undoing that rejection can tell its entries changed.
update journal_entries set title = $2, body = $3, seconds = $4, submission_id = null
where id = $1
returning *;

-- name: DeleteJournalEntry :exec
delete from journal_entries where id = $1;

-- name: ClaimJournalEntries :exec
-- A ship claims every unclaimed entry of its project.
update journal_entries set submission_id = sqlc.arg(submission_id)
where journal_entries.project_id = sqlc.arg(project_id) and journal_entries.seconds > 0
  and (journal_entries.submission_id is null or journal_entries.submission_id in (select rejected.id from submissions rejected where rejected.status = 'rejected'));

-- name: SubmissionJournalSeconds :one
select coalesce(sum(seconds), 0)::bigint from journal_entries where submission_id = $1;
