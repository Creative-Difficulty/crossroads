-- name: ListPeople :many
-- People with a project on their profile (api/people.go), the most approved
-- hours first.
-- The name searched is the one profiles show: the one they chose, or else
-- the first of their Hack Club name, so a search can't find anyone by a last
-- name nobody sees. pattern is an ILIKE pattern, already escaped.
select u.id, u.name, u.name_customized, u.slack_id,
    count(distinct p.id)::bigint as projects,
    coalesce(sum(s.approved_seconds) filter (where s.status = 'approved'), 0)::bigint as approved_seconds
from users u
join projects p on p.user_id = u.id and p.resubmit_blocked_at is null
left join submissions s on s.project_id = p.id
where sqlc.narg(pattern)::text is null
    or (case when u.name_customized then u.name else split_part(trim(u.name), ' ', 1) end) ilike sqlc.narg(pattern)::text
group by u.id
order by approved_seconds desc, u.id
limit $1;
