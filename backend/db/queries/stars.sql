-- name: StarProfile :exec
insert into profile_stars (user_id, starrer_id) values ($1, $2)
on conflict do nothing;

-- name: UnstarProfile :exec
delete from profile_stars where user_id = $1 and starrer_id = $2;

-- name: ProfileStars :one
-- How many stars someone's profile has, and whether viewer_id gave one.
select count(*)::bigint as stars,
    coalesce(bool_or(starrer_id = sqlc.arg(viewer_id)), false)::boolean as starred
from profile_stars where user_id = sqlc.arg(user_id);
