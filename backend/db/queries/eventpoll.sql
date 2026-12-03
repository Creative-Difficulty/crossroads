-- The departure-date poll on Home (api/eventpoll.go).

-- name: EventDateVote :one
select choice from event_date_votes where user_id = $1;

-- name: SetEventDateVote :exec
insert into event_date_votes (user_id, choice) values ($1, $2)
on conflict (user_id) do update set choice = excluded.choice, updated_at = now();

-- name: DeleteEventDateVote :exec
delete from event_date_votes where user_id = $1;

-- name: EventDateTally :many
select choice, count(*)::bigint as votes from event_date_votes group by choice order by choice;

-- name: EventPollResponses :many
-- Everyone who has voted, earliest first, with the hours they've logged and
-- shipped. Logged is the activity poller's Hackatime time on their linked
-- projects, as the admin Stats tab counts it. Shipped counts approved ships
-- at the hours approved, and ships still in review (waiting for review, the
-- fraud check or HQ) at the hours they claim; rejected ones don't count.
select users.id, users.name, users.email, users.slack_id, v.choice, v.updated_at as voted_at,
    (select coalesce(sum(a.seconds), 0) from project_activity a
        join projects p on p.id = a.project_id
        where p.user_id = users.id)::bigint as logged_seconds,
    (select coalesce(sum(case when s.status = 'approved' then coalesce(s.approved_seconds, 0) else s.new_seconds end), 0)
        from submissions s
        join projects p on p.id = s.project_id
        where p.user_id = users.id
            and s.status in ('approved', 'pending', 'fraud_check', 'awaiting_hq'))::bigint as shipped_seconds
from event_date_votes v
join users on users.id = v.user_id
order by v.updated_at, users.id;
