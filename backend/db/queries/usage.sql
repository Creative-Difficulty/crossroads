-- How reviewers and admins use the platform (api/usage.go).

-- name: AddUsageEvents :copyfrom
insert into usage_events (user_id, kind, target, page, submission_id, ms) values ($1, $2, $3, $4, $5, $6);

-- name: UsageByTarget :many
-- Each thing used in [starts, ends): how often, by how many people, on how
-- many ships, and for views the median and total time on screen.
select kind, target,
    count(*)::bigint as uses,
    count(distinct user_id)::bigint as people,
    count(distinct submission_id)::bigint as ships,
    coalesce(percentile_cont(0.5) within group (order by ms) filter (where ms is not null), 0)::float8 as median_ms,
    coalesce(sum(ms), 0)::bigint as total_ms
from usage_events
where at >= sqlc.arg(starts) and at < sqlc.arg(ends)
    and (sqlc.narg(user_id)::bigint is null or user_id = sqlc.narg(user_id))
group by kind, target
order by kind, uses desc, target;

-- name: UsageByPerson :many
-- Each person's use in [starts, ends): ships opened, and how much of each kind.
select users.id, users.name,
    count(distinct u.submission_id) filter (where u.kind = 'page' and u.submission_id is not null)::bigint as ships_opened,
    count(*) filter (where u.kind = 'link')::bigint as links,
    count(*) filter (where u.kind = 'panel')::bigint as panels,
    count(*) filter (where u.kind = 'edit')::bigint as edits,
    count(*) filter (where u.kind = 'page')::bigint as pages,
    coalesce(sum(u.ms) filter (where u.kind = 'view'), 0)::bigint as view_ms
from usage_events u
join users on users.id = u.user_id
where u.at >= sqlc.arg(starts) and u.at < sqlc.arg(ends)
group by users.id
order by lower(users.name), users.id;

-- name: ReviewerHabits :many
-- How each person reviewed in [starts, ends), from their decisions (no redos):
-- the mix of decisions, how much of the claimed time their first-review
-- approvals kept, how often they deflated or went over Hackatime, how much
-- feedback they wrote, how often their approvals were sent back later, how
-- their hard rejects' checks came out, and how long each review took, from
-- first opening the ship (usage_events, within 6 hours before) to deciding.
-- A JOURNAL.md ship claims no time, so its hours aren't kept or over anything.
select users.id, users.name,
    count(*)::bigint as reviews,
    count(*) filter (where d.kind in ('approval', 'fraud_pass', 'final_approval'))::bigint as approvals,
    count(*) filter (where d.kind = 'rejection' and not d.blocks_resubmit)::bigint as soft_rejects,
    count(*) filter (where d.kind = 'rejection' and d.blocks_resubmit)::bigint as hard_rejects,
    count(*) filter (where d.kind = 'sent_back')::bigint as sent_back,
    count(*) filter (where c.verdict = 'softened')::bigint as hard_rejects_softened,
    count(*) filter (where d.stage = 'pending' and d.kind = 'approval' and exists (
        select 1 from ship_events later
        where later.submission_id = d.submission_id and later.kind = 'sent_back' and later.id > d.id
    ))::bigint as approvals_sent_back,
    coalesce(sum(d.seconds) filter (where d.stage = 'pending' and d.kind = 'approval' and s.journal_commit is null), 0)::bigint as seconds_approved,
    coalesce(sum(s.new_seconds) filter (where d.stage = 'pending' and d.kind = 'approval'), 0)::bigint as seconds_claimed,
    count(*) filter (where d.deflation_reason is not null)::bigint as deflated,
    count(*) filter (where d.stage = 'pending' and d.kind = 'approval' and d.seconds > s.new_seconds and s.journal_commit is null)::bigint as over_hackatime,
    coalesce(percentile_cont(0.5) within group (order by length(d.message)) filter (where d.message is not null), 0)::float8 as median_feedback_chars,
    count(opened.at)::bigint as timed,
    coalesce(percentile_cont(0.5) within group (order by extract(epoch from d.created_at - opened.at)) filter (where opened.at is not null), 0)::float8 as median_seconds
from ship_events d
join users on users.id = d.actor_id
join submissions s on s.id = d.submission_id
left join hard_reject_checks c on c.ship_event_id = d.id
left join lateral (
    select min(u.at) as at from usage_events u
    where u.user_id = d.actor_id and u.submission_id = d.submission_id and u.kind = 'page'
        and u.at <= d.created_at and u.at > d.created_at - interval '6 hours'
) opened on opened.at is not null
where d.kind in ('approval', 'rejection', 'fraud_pass', 'final_approval', 'sent_back')
    and not d.redo
    and d.created_at >= sqlc.arg(starts) and d.created_at < sqlc.arg(ends)
group by users.id
order by reviews desc, lower(users.name), users.id;

-- name: ReviewHeatmap :many
-- Reviews in [starts, ends) by Eastern weekday (1 Monday … 7 Sunday) and hour.
select extract(isodow from d.created_at at time zone 'America/New_York')::integer as weekday,
    extract(hour from d.created_at at time zone 'America/New_York')::integer as hour,
    count(*)::bigint as reviews
from ship_events d
where d.kind in ('approval', 'rejection', 'fraud_pass', 'final_approval', 'sent_back')
    and d.created_at >= sqlc.arg(starts) and d.created_at < sqlc.arg(ends)
group by 1, 2
order by 1, 2;
