-- name: GetOnboarding :one
select * from onboardings where user_id = $1;

-- name: CreateOnboarding :one
insert into onboardings (user_id, destination, weekly_hours, punch, project_id)
values ($1, $2, $3, $4, $5)
returning *;

-- name: SetOnboardingStage :one
update users set onboarding_stage = $2 where id = $1
returning *;

-- name: FinishOnboarding :exec
update onboardings set finished_at = coalesce(finished_at, now()) where user_id = $1;

-- name: GetOnboardingProgress :one
-- Whether they've made a project, and counted any Hackatime toward one.
select
    exists (select 1 from projects where projects.user_id = sqlc.arg(user_id)) as has_project,
    exists (select 1 from project_hackatime_projects p where p.user_id = sqlc.arg(user_id)) as has_link;
