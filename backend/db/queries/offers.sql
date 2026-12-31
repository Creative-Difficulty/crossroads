-- Telling reviewers about new ships (api/offers.go).

-- name: LockOffers :exec
-- One offer is worked out at a time, so two ships never go to one reviewer.
select pg_advisory_xact_lock(7210070);

-- name: ListOfferingSubmissions :many
-- Ships still going round the waiting reviewers, in the queue's order, each
-- with the offer that's open on it, if any.
select
    s.id,
    s.status,
    s.returned_to,
    s.claimed_by,
    s.new_seconds,
    coalesce(s.claim_expires_at > statement_timestamp(), false)::boolean as claimed,
    p.user_id as owner_id,
    p.hardware,
    p.name as project_name,
    o.id as offer_id,
    o.user_id as offer_user_id,
    coalesce(o.expires_at <= statement_timestamp(), false)::boolean as offer_expired,
    exists (
        select 1 from review_waiters w join users u on u.id = w.user_id
        where w.user_id = o.user_id
            and (case when p.hardware then 'hardware' else 'review' end) = any (w.stages)
            and (u.role in ('admin', 'superadmin') or (u.role = 'reviewer' and case when p.hardware then u.can_hardware_review else u.can_review end))
            and not exists (
                select 1 from submissions busy
                where busy.claimed_by = w.user_id and busy.id <> s.id
                    and busy.claim_expires_at > statement_timestamp()
            )
    ) as still_eligible
from submissions s
join projects p on p.id = s.project_id
left join review_offers o on o.submission_id = s.id and o.state = 'offered'
where s.offering
order by
    exists (
        select 1 from special_stamps
        join special_stamp_types on special_stamp_types.id = special_stamps.special_stamp_type_id
        where special_stamps.submission_id = s.id and special_stamp_types.effect = 'priority_review'
    ) desc,
    s.submitted_at, s.id
for update of s;

-- name: NextOfferWaiter :one
-- Who a ship is offered to next: of the reviewers waiting on its queue whose
-- page asked in the last live_seconds, whoever has waited longest. Not its
-- maker, anyone who's had it offered or skipped it lately, anyone with
-- a live claim or another offer to answer, or anyone with a ship in the queue they could
-- take now: they aren't waiting for one.
select w.user_id, w.dm, u.name, u.slack_id
from review_waiters w
join users u on u.id = w.user_id
where sqlc.arg(stage)::text = any (w.stages)
    and w.seen_at > statement_timestamp() - make_interval(secs => sqlc.arg(live_seconds)::int)
    and w.user_id <> sqlc.arg(owner_id)::bigint
    and (u.role in ('admin', 'superadmin') or (u.role = 'reviewer' and case when sqlc.arg(stage)::text = 'hardware' then u.can_hardware_review else u.can_review end))
    and not exists (
        select 1 from submissions busy
        where busy.claimed_by = w.user_id and busy.claim_expires_at > statement_timestamp()
    )
    and not exists (
        select 1 from review_offers o
        where o.user_id = w.user_id and (o.submission_id = sqlc.arg(submission_id)::bigint or o.state = 'offered')
    )
    and not exists (
        select 1 from review_skips k
        where k.submission_id = sqlc.arg(submission_id)::bigint and k.user_id = w.user_id
            and k.skipped_at > statement_timestamp() - interval '3 hours'
    )
    and not exists (
        select 1 from submissions s
        join projects p on p.id = s.project_id
        where s.status = 'pending' and not s.offering and s.id <> sqlc.arg(submission_id)::bigint
            and (case when p.hardware then 'hardware' else 'review' end) = any (w.stages)
            and (s.claimed_by is null or s.claim_expires_at <= statement_timestamp())
            and (s.returned_to is null or s.returned_to = w.user_id)
            and p.user_id <> w.user_id
            and not exists (
                select 1 from review_skips k
                where k.submission_id = s.id and k.user_id = w.user_id
                    and k.skipped_at > statement_timestamp() - interval '3 hours'
            )
    )
order by w.waiting_since, w.user_id
limit 1;

-- name: CountOpenShipsFor :one
-- Ships in the reviewer's queues that they could take now: nobody has them,
-- they aren't theirs or sent back to someone else, and they haven't skipped
-- them lately. The same ships that keep NextOfferWaiter from picking them.
select count(*) from submissions s
join projects p on p.id = s.project_id
where s.status = 'pending' and not s.offering
    and (case when p.hardware then 'hardware' else 'review' end) = any (sqlc.arg(stages)::text[])
    and (s.claimed_by is null or s.claim_expires_at <= statement_timestamp())
    and (s.returned_to is null or s.returned_to = sqlc.arg(user_id)::bigint)
    and p.user_id <> sqlc.arg(user_id)::bigint
    and not exists (
        select 1 from review_skips k
        where k.submission_id = s.id and k.user_id = sqlc.arg(user_id)::bigint
            and k.skipped_at > statement_timestamp() - interval '3 hours'
    );

-- name: CreateOffer :one
insert into review_offers (submission_id, user_id, expires_at)
values ($1, $2, statement_timestamp() + make_interval(secs => sqlc.arg(seconds)::int))
returning *;

-- name: HoldForOffer :exec
-- The ship is claimed in the reviewer's name for as long as the offer lasts.
update submissions set claimed_by = sqlc.arg(user_id), claim_expires_at = sqlc.arg(expires_at) where id = sqlc.arg(id);

-- name: EndOffer :execrows
update review_offers set state = $2, ended_at = statement_timestamp() where id = $1 and state = 'offered';

-- name: EndOffering :exec
-- The ship has been round everyone waiting, or was taken: it's the queue's now.
update submissions set offering = false where id = $1;

-- name: GetOfferToAnswer :one
-- An offer, for whoever it was made to to accept or pass. answerable is
-- false once it's been answered or has run out.
select sqlc.embed(review_offers), (review_offers.state = 'offered' and review_offers.expires_at > clock_timestamp())::boolean as answerable,
    (select p.hardware from submissions s join projects p on p.id = s.project_id where s.id = review_offers.submission_id)::boolean as hardware
from review_offers
where review_offers.id = $1 and review_offers.user_id = $2
for update;

-- name: GetOpenOfferForUser :one
-- The ship a reviewer has been offered and can still answer.
select
    o.id,
    o.submission_id,
    o.expires_at,
    greatest(extract(epoch from o.expires_at - statement_timestamp()), 0)::float8 as seconds_left,
    s.new_seconds,
    p.name as project_name,
    p.hardware,
    p.category,
    p.repo_language
from review_offers o
join submissions s on s.id = o.submission_id
join projects p on p.id = s.project_id
join review_waiters w on w.user_id = o.user_id
where (case when p.hardware then 'hardware' else 'review' end) = any (w.stages)
    and o.user_id = $1 and o.state = 'offered' and o.expires_at > statement_timestamp()
    and s.offering and s.status = 'pending' and s.claimed_by = o.user_id
    and s.claim_expires_at = o.expires_at;

-- name: ListOffersForSubmission :many
-- Everyone a ship was offered to, in order: for tests and for looking into
-- where a ship went.
select * from review_offers where submission_id = $1 order by id;

-- name: GetWaiter :one
select w.*, exists (
    select 1 from submissions s where s.claimed_by = w.user_id
        and not s.offering and s.claim_expires_at > statement_timestamp()
) as reviewing
from review_waiters w where w.user_id = $1;

-- name: SetWaiter :one
-- Turns telling a reviewer about new ships on (for some queues) or off (for
-- none). Turning it on, or coming back after a while away, puts them at the
-- back of the line.
insert into review_waiters (user_id, stages, dm)
values (sqlc.arg(user_id), sqlc.arg(stages), sqlc.arg(dm))
on conflict (user_id) do update set
    stages = excluded.stages,
    dm = excluded.dm,
    misses = 0,
    lapsed = false,
    waiting_since = case
        when cardinality(review_waiters.stages) = 0 or review_waiters.seen_at < statement_timestamp() - interval '2 minutes' then statement_timestamp()
        else review_waiters.waiting_since
    end,
    seen_at = statement_timestamp()
returning *;

-- name: TouchWaiter :exec
-- Their review page is open and asking. Back after a while away, they go to
-- the back of the line.
update review_waiters set
    waiting_since = case when seen_at < statement_timestamp() - interval '2 minutes' then statement_timestamp() else waiting_since end,
    seen_at = statement_timestamp()
where user_id = $1 and cardinality(stages) > 0;

-- name: WaiterOffered :exec
-- They've had their turn: the back of the line.
update review_waiters set waiting_since = statement_timestamp() where user_id = $1;

-- name: WaiterAnswered :exec
update review_waiters set misses = 0 where user_id = $1;

-- name: WaiterMissed :exec
-- They let an offer run out. After max_misses in a row it turns itself off.
update review_waiters set
    misses = misses + 1,
    stages = case when misses + 1 >= sqlc.arg(max_misses)::int then '{}' else stages end,
    lapsed = misses + 1 >= sqlc.arg(max_misses)::int
where user_id = sqlc.arg(user_id);
