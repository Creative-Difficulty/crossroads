-- name: ListPeople :many
-- People with a public profile and a project on it (api/people.go), the most approved
-- hours first, or sort_by: 'stamps' (the special stamps they have, coupons
-- spent aside), 'tickets' (earned by their ships, as their profile shows),
-- 'stars' (other people's stars on their profile) or 'joined' (the newest
-- first). Ties go to the most approved hours.
-- The name searched is the one profiles show: the one they chose, or else
-- the first of their Hack Club name, so a search can't find anyone by a last
-- name nobody sees. pattern is an ILIKE pattern, already escaped.
with people as (
    select u.id, u.name, u.name_customized, u.slack_id, u.created_at,
        count(distinct p.id)::bigint as projects,
        coalesce(sum(s.approved_seconds) filter (where s.status = 'approved'), 0)::bigint as approved_seconds,
        (select count(*) from special_stamps ss
         where ss.user_id = u.id and ss.order_id is null and ss.submission_id is null)::bigint as stamps,
        (select coalesce(sum(l.amount), 0) from stamp_ledger l
         where l.user_id = u.id and l.submission_id is not null)::bigint as tickets,
        (select count(*) from profile_stars ps where ps.user_id = u.id)::bigint as stars
    from users u
    join projects p on p.user_id = u.id and p.resubmit_blocked_at is null
    left join submissions s on s.project_id = p.id
    where u.profile_public_at is not null
        and (sqlc.narg(pattern)::text is null
            or (case when u.name_customized then u.name else split_part(trim(u.name), ' ', 1) end) ilike sqlc.narg(pattern)::text)
    group by u.id
)
select id, name, name_customized, slack_id, created_at, projects, approved_seconds, stamps, tickets, stars
from people
order by
    case when sqlc.arg(sort_by)::text = 'stamps' then stamps end desc,
    case when sqlc.arg(sort_by)::text = 'tickets' then tickets end desc,
    case when sqlc.arg(sort_by)::text = 'stars' then stars end desc,
    case when sqlc.arg(sort_by)::text = 'joined' then created_at end desc,
    approved_seconds desc, id
limit sqlc.arg(max_people);

-- name: TicketsEarned :one
-- The tickets someone's ships have earned them (payouts and bonuses, less any
-- taken back by a hard reject): what profiles show, not their balance, so
-- what they've spent stays their business.
select coalesce(sum(amount), 0)::bigint from stamp_ledger
where user_id = $1 and submission_id is not null;

-- name: RandomPerson :one
-- Someone to visit from a profile's neighbouring boxcars: anyone with a
-- project on their profile (as ListPeople counts them), but not the ones in
-- not_ids (the profile they're on, and themselves).
select u.id from users u
where u.id <> all(sqlc.arg(not_ids)::bigint[])
    and u.profile_public_at is not null
    and exists (select 1 from projects p where p.user_id = u.id and p.resubmit_blocked_at is null)
order by random()
limit 1;

-- name: ListPublicProjects :many
-- Every project on a public profile (not hard-rejected), with its owner,
-- as GET /people/projects lists them: the most approved hours first, or the
-- most stamps stuck on it, the newest, or the most recently shipped. Only
-- ships a profile shows count: approved ones, and the latest if it's in
-- review. pattern is an ILIKE pattern for the project's name, already escaped.
with shown as (
    select p.id, p.name, p.description, p.repo_url, p.demo_url, p.screenshot_url, p.category, p.hardware, p.created_at,
        u.id as owner_id, u.name as owner_name, u.name_customized as owner_name_customized, u.slack_id as owner_slack_id,
        coalesce((select sum(s.approved_seconds) from submissions s where s.project_id = p.id and s.status = 'approved'), 0)::bigint as approved_seconds,
        exists (select 1 from submissions s where s.project_id = p.id and s.status = 'approved') as approved,
        coalesce((select s.status in ('pending', 'fraud_check', 'awaiting_hq', 'reject_check') from submissions s
            where s.project_id = p.id order by s.id desc limit 1), false)::boolean as in_review,
        (select count(*) from submissions s where s.project_id = p.id and s.status = 'approved')::bigint as ships,
        (select count(*) from special_stamps ss where ss.project_id = p.id)::bigint as stamps,
        shipped.at as last_shipped_at
    from projects p
    join users u on u.id = p.user_id
    left join lateral (select s.submitted_at as at from submissions s where s.project_id = p.id and (s.status = 'approved'
            or s.id = (select max(l.id) from submissions l where l.project_id = p.id)
                and s.status in ('pending', 'fraud_check', 'awaiting_hq', 'reject_check'))
        order by s.submitted_at desc limit 1) shipped on true
    where p.resubmit_blocked_at is null
        and u.profile_public_at is not null
        and (sqlc.narg(pattern)::text is null or p.name ilike sqlc.narg(pattern)::text)
)
select id, name, description, repo_url, demo_url, screenshot_url, category, hardware, created_at,
    owner_id, owner_name, owner_name_customized, owner_slack_id, approved_seconds, approved, in_review, ships, stamps
from shown
order by case when sqlc.arg(sort_by)::text = 'stamps' then stamps end desc,
    case when sqlc.arg(sort_by)::text = 'newest' then created_at end desc,
    case when sqlc.arg(sort_by)::text = 'shipped' then last_shipped_at end desc nulls last,
    approved_seconds desc, id desc
limit sqlc.arg(max_projects);
