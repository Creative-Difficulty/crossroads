-- Lapse timelapses linked to projects (api/lapse.go).

-- name: ListProjectTimelapses :many
select * from project_timelapses where project_id = $1 order by created_at, lapse_id;

-- name: AddProjectTimelapse :execrows
-- Nothing happens if it's already linked, to this project or another.
insert into project_timelapses (lapse_id, project_id, user_id) values ($1, $2, $3)
on conflict (lapse_id) do nothing;

-- name: GetProjectTimelapse :one
select * from project_timelapses where lapse_id = $1;

-- name: RemoveProjectTimelapse :execrows
delete from project_timelapses where project_id = $1 and lapse_id = $2;
