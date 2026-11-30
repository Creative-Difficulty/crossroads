-- name: ListReviewsForPay :many
-- Every review (what GET /review/stats counts, except redos: a reviewer
-- changing a review that was sent back to them was already paid for it),
-- with what reviewer pay needs to work out its worth (api/compensation.go):
-- the Eastern day, whether it's a hard reject and what its check said, and
-- whether it's been paid or is on an open invoice. Each reviewer's oldest
-- first. Everyone's, or one reviewer's.
select e.id, e.actor_id::bigint as reviewer_id, e.kind, e.blocks_resubmit, e.created_at, e.submission_id,
    ((e.created_at at time zone 'America/New_York')::date)::text as day,
    c.verdict as check_verdict,
    (c.ship_event_id is not null)::boolean as checked,
    pe.payment_id as paid_by_payment,
    coalesce(pe.amount, rp.rate) as paid_amount, -- per review; a flat-rate payment's rate; null for the trial's
    rp.currency as paid_currency,
    coalesce(rp.trial, false)::boolean as paid_in_trial,
    coalesce(open_invoice.invoice_id, 0)::bigint as invoice_id, -- 0: on none
    coalesce(open_invoice.cents, 0)::integer as invoice_cents
from ship_events e
left join hard_reject_checks c on c.ship_event_id = e.id
left join review_payment_events pe on pe.ship_event_id = e.id
left join review_payments rp on rp.id = pe.payment_id
left join lateral (
    select ie.invoice_id, ie.cents from review_invoice_events ie
    join review_invoices i on i.id = ie.invoice_id
    where ie.ship_event_id = e.id and i.canceled_at is null and i.payment_id is null
    limit 1
) open_invoice on true
where e.kind in ('approval', 'rejection', 'fraud_pass', 'final_approval', 'sent_back')
    and not e.redo
    and e.actor_id is not null
    and (sqlc.narg(reviewer_id)::bigint is null or e.actor_id = sqlc.narg(reviewer_id))
order by e.actor_id, e.created_at, e.id;

-- name: ListTrialReviews :many
-- A reviewer's first 10 reviews, for an admin to look over.
select e.id, e.kind, e.blocks_resubmit, e.created_at, e.submission_id, projects.name as project_name
from ship_events e
join submissions on submissions.id = e.submission_id
join projects on projects.id = submissions.project_id
where e.actor_id = $1
    and e.kind in ('approval', 'rejection', 'fraud_pass', 'final_approval', 'sent_back')
    and not e.redo
order by e.created_at, e.id
limit 10;

-- name: ListReviewersForPay :many
-- Everyone who has made a review, and what they've been paid for them: in
-- tickets, and in US cents.
select users.id, users.name, users.slack_id,
    coalesce((select sum(rp.amount) from review_payments rp where rp.reviewer_id = users.id and rp.currency = 'tickets'), 0)::bigint as paid_tickets,
    coalesce((select sum(rp.amount) from review_payments rp where rp.reviewer_id = users.id and rp.currency = 'usd'), 0)::bigint as paid_cents
from users
where exists (
    select 1 from ship_events e
    where e.actor_id = users.id and e.kind in ('approval', 'rejection', 'fraud_pass', 'final_approval', 'sent_back')
        and not e.redo
)
order by lower(users.name), users.id;

-- name: PaidToReviewer :one
-- What a reviewer has been paid for reviews: in tickets, and in US cents.
select
    coalesce(sum(amount) filter (where currency = 'tickets'), 0)::bigint as tickets,
    coalesce(sum(amount) filter (where currency = 'usd'), 0)::bigint as cents
from review_payments where reviewer_id = $1;

-- name: ListReviewPayments :many
select sqlc.embed(review_payments), reviewer.name as reviewer_name, coalesce(payer.name, '')::text as paid_by_name
from review_payments
join users reviewer on reviewer.id = review_payments.reviewer_id
left join users payer on payer.id = review_payments.paid_by
where review_payments.currency = any(sqlc.arg(currencies)::text[])
order by review_payments.id desc
limit 100;

-- name: CreateReviewPayment :one
insert into review_payments (reviewer_id, paid_by, currency, reviews, rate, amount, ledger_id, note, trial)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9)
returning *;

-- name: MarkReviewsPaid :execrows
-- amounts lines up with event_ids; a null amount (the trial's) is fine.
insert into review_payment_events (ship_event_id, payment_id, amount)
select unnest(sqlc.arg(event_ids)::bigint[]), sqlc.arg(payment_id)::bigint, unnest(sqlc.arg(amounts)::int[]);

-- name: GetPayProfile :one
select * from reviewer_pay_profiles where user_id = $1;

-- name: ListPayProfiles :many
select * from reviewer_pay_profiles;

-- name: SetPayMethod :one
insert into reviewer_pay_profiles (user_id, method) values ($1, $2)
on conflict (user_id) do update set method = excluded.method, updated_at = now()
returning *;

-- name: SetUSDEnabled :one
insert into reviewer_pay_profiles (user_id, usd_enabled) values ($1, $2)
on conflict (user_id) do update set usd_enabled = excluded.usd_enabled, updated_at = now()
returning *;

-- name: PassTrial :one
insert into reviewer_pay_profiles (user_id, trial_passed_at, trial_passed_by) values ($1, now(), $2)
on conflict (user_id) do update set trial_passed_at = coalesce(reviewer_pay_profiles.trial_passed_at, now()),
    trial_passed_by = coalesce(reviewer_pay_profiles.trial_passed_by, excluded.trial_passed_by), updated_at = now()
returning *;

-- name: ListCrunchPeriods :many
select * from review_crunch_periods order by starts_at desc, id desc;

-- name: CreateCrunchPeriod :one
insert into review_crunch_periods (name, starts_at, ends_at, tickets_per_review, cents_per_review, created_by)
values ($1, $2, $3, $4, $5, $6)
returning *;

-- name: UpdateCrunchPeriod :one
update review_crunch_periods
set name = $2, starts_at = $3, ends_at = $4, tickets_per_review = $5, cents_per_review = $6
where id = $1
returning *;

-- name: DeleteCrunchPeriod :execrows
delete from review_crunch_periods where id = $1;

-- name: CreateReviewInvoice :one
insert into review_invoices (reviewer_id, cents, reviews, first_day, last_day)
values ($1, $2, $3, $4, $5)
returning *;

-- name: AddReviewInvoiceEvents :execrows
insert into review_invoice_events (invoice_id, ship_event_id, cents, soft_reject)
select sqlc.arg(invoice_id)::bigint, unnest(sqlc.arg(event_ids)::bigint[]), unnest(sqlc.arg(cents)::int[]), unnest(sqlc.arg(soft)::boolean[]);

-- name: ListReviewInvoices :many
-- Invoices, the newest first: one reviewer's, or everyone's.
select sqlc.embed(review_invoices), reviewer.name as reviewer_name
from review_invoices
join users reviewer on reviewer.id = review_invoices.reviewer_id
where sqlc.narg(reviewer_id)::bigint is null or review_invoices.reviewer_id = sqlc.narg(reviewer_id)
order by review_invoices.id desc
limit 200;

-- name: GetReviewInvoice :one
select sqlc.embed(review_invoices), reviewer.name as reviewer_name, reviewer.email as reviewer_email, reviewer.slack_id as reviewer_slack_id
from review_invoices
join users reviewer on reviewer.id = review_invoices.reviewer_id
where review_invoices.id = $1;

-- name: LockReviewInvoice :one
select * from review_invoices where id = $1 for update;

-- name: ListReviewInvoiceLines :many
-- An invoice's reviews by Eastern day and rate: one line each.
select ((e.created_at at time zone 'America/New_York')::date)::text as day,
    ie.soft_reject, ie.cents, count(*)::bigint as reviews
from review_invoice_events ie
join ship_events e on e.id = ie.ship_event_id
where ie.invoice_id = $1
group by day, ie.soft_reject, ie.cents
order by day, ie.soft_reject, ie.cents;

-- name: ListReviewInvoiceEvents :many
select ship_event_id, cents from review_invoice_events where invoice_id = $1 order by ship_event_id;

-- name: CancelReviewInvoice :one
update review_invoices set canceled_at = now(), canceled_by = $2
where id = $1 and canceled_at is null and payment_id is null
returning *;

-- name: MarkReviewInvoicePaid :one
update review_invoices set payment_id = $2
where id = $1 and canceled_at is null and payment_id is null
returning *;

-- name: SetAutoPayReviewTickets :one
update review_settings set auto_pay_review_tickets = $1, auto_pay_review_tickets_by = $2 returning *;
