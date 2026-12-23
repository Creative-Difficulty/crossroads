-- name: UploadInShippedWork :one
-- Whether an image user_id uploaded is in their work reviewers have seen: a
-- journal entry a ship in review or approved claimed, any journal entry that's
-- read-only (of a hard-rejected project, which is kept as it was, or one that
-- doesn't keep its journal on Crossroads anymore), or the screenshot of a
-- project that has shipped. Those can't be deleted. Only the uploader's own
-- projects are searched, by projects.user_id.
select (exists (
    select 1 from journal_entries
    join projects on projects.id = journal_entries.project_id
    left join submissions on submissions.id = journal_entries.submission_id
    where projects.user_id = sqlc.arg(user_id)
      and (submissions.status <> 'rejected' or projects.resubmit_blocked_at is not null
           or not (projects.hardware and projects.journal_mode is not distinct from 'crossroads'))
      and strpos(journal_entries.body, sqlc.arg(url)::text) > 0
) or exists (
    select 1 from projects
    where projects.user_id = sqlc.arg(user_id)
      and projects.screenshot_url = sqlc.arg(url)::text
      and exists (select 1 from submissions where submissions.project_id = projects.id)
))::boolean;
