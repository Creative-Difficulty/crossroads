-- +goose Up

-- Every hard reject (a rejection with blocks_resubmit) and what HQ or an
-- admin made of it. One made by someone with HQ powers is upheld when it's
-- made. Anyone else's waits (verdict null) with its ship at reject_check:
--   upheld    it takes effect as a hard reject
--   softened  it goes out as a soft reject instead, or (for one that had
--             already taken effect) the project was let back in
--   requeued  the ship went back to the review queue, its owner none the wiser
-- Reviewer pay pays a hard reject as a full review only once it's upheld
-- (api/compensation.go).
create table hard_reject_checks (
    ship_event_id bigint primary key references ship_events (id),
    submission_id bigint not null references submissions (id),
    verdict text check (verdict in ('upheld', 'softened', 'requeued')),
    checked_by bigint references users (id), -- null: worked out by this migration
    checked_at timestamptz,
    note text,
    -- Held back from the ship's owner until it's checked (the ship waited at
    -- reject_check). Its feedback stays hidden from them unless the check
    -- sends it out (upheld or softened).
    held boolean not null default false,
    created_at timestamptz not null default now(),
    check ((verdict is null) = (checked_at is null))
);

create index hard_reject_checks_waiting on hard_reject_checks (created_at) where verdict is null;

create index on hard_reject_checks (submission_id);

-- A ship held at reject_check keeps the hours it showed (approved, if it was
-- rejected at the fraud check or HQ; none, if at review), so to its owner it
-- looks just as it did before the hard reject.
alter table submissions
    drop constraint submissions_approved_seconds_set,
    add constraint submissions_approved_seconds_set
        check (status = 'reject_check' or (status in ('fraud_check', 'awaiting_hq', 'approved')) = (approved_seconds is not null));

-- Hard rejects from before: they took effect when they were made. Upheld if
-- whoever made it has HQ powers now; softened if the project has been let
-- back in since; otherwise waiting, so HQ or an admin can agree with it (and
-- its reviewer gets paid for it in full) or undo it.
insert into hard_reject_checks (ship_event_id, submission_id, verdict, checked_by, checked_at, note, created_at)
select e.id, e.submission_id,
    case
        when u.role in ('admin', 'superadmin') or u.can_hq_review then 'upheld'
        when p.resubmit_blocked_at is null then 'softened'
    end,
    case when u.role in ('admin', 'superadmin') or u.can_hq_review then e.actor_id end,
    case
        when u.role in ('admin', 'superadmin') or u.can_hq_review then e.created_at
        when p.resubmit_blocked_at is null then now()
    end,
    case
        when u.role in ('admin', 'superadmin') or u.can_hq_review then 'Made by HQ or an admin.'
        when p.resubmit_blocked_at is null then 'The project was let back in before hard reject checks existed.'
    end,
    e.created_at
from ship_events e
join users u on u.id = e.actor_id
join submissions s on s.id = e.submission_id
join projects p on p.id = s.project_id
where e.kind = 'rejection' and e.blocks_resubmit;

-- +goose Down
-- Ships still waiting go back to the review queue.
update submissions set status = 'pending', approved_seconds = null, feedback = null, internal_notes = null,
    reviewer_id = null, reviewed_at = null, fraud_reviewer_id = null, fraud_reviewed_at = null,
    hq_reviewer_id = null, hq_reviewed_at = null, returned_to = null
where status = 'reject_check';
alter table submissions
    drop constraint submissions_approved_seconds_set,
    add constraint submissions_approved_seconds_set
        check ((status in ('fraud_check', 'awaiting_hq', 'approved')) = (approved_seconds is not null));
drop table hard_reject_checks;
