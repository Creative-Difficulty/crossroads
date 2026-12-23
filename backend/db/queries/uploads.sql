-- name: UploadInUse :one
-- Whether an image user_id uploaded is still in one of their journal entries,
-- a project's screenshot, or in their profile. Those can't be deleted.
select (exists (
    select 1 from journal_entries
    join projects on projects.id = journal_entries.project_id
    where projects.user_id = sqlc.arg(user_id)
      and strpos(journal_entries.body, sqlc.arg(url)::text) > 0
) or exists (
    select 1 from projects
    where projects.user_id = sqlc.arg(user_id)
      and projects.screenshot_url = sqlc.arg(url)::text
) or exists (
    select 1 from users
    where users.id = sqlc.arg(user_id)
      and strpos(users.profile_html, sqlc.arg(url)::text) > 0
))::boolean;
