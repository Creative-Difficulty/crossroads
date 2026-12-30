-- name: UploadInUse :one
-- Whether an image user_id uploaded is still in one of their journal entries,
-- a project's screenshot, or in their profile. Those can't be deleted. It's
-- looked for by its file name (random, so nothing else has it) in any
-- capitals, since a link's host can be written in any.
select (exists (
    select 1 from journal_entries
    join projects on projects.id = journal_entries.project_id
    where projects.user_id = sqlc.arg(user_id)
      and strpos(lower(journal_entries.body), lower(sqlc.arg(name)::text)) > 0
) or exists (
    select 1 from projects
    where projects.user_id = sqlc.arg(user_id)
      and strpos(lower(projects.screenshot_url), lower(sqlc.arg(name)::text)) > 0
) or exists (
    select 1 from users
    where users.id = sqlc.arg(user_id)
      and strpos(lower(users.profile_html), lower(sqlc.arg(name)::text)) > 0
))::boolean;
