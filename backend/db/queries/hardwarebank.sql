-- The hardware bank (api/hardwarebank.go).

-- name: CurrentHardwareBank :one
-- The bank to show: the latest that's started, while it's running, or once
-- unlocked, for a week after it ends so everyone has time to claim.
select * from hardware_banks
where starts_at <= now()
    and (ends_at > now() or (unlocked_at is not null and ends_at + interval '7 days' > now()))
order by starts_at desc, id desc
limit 1;

-- name: CountHardwareQueue :one
-- Hardware ships waiting for a reviewer: the hardware queue's count.
select count(*)::bigint from submissions s
join projects p on p.id = s.project_id
where s.status = 'pending' and p.hardware;

-- name: UnlockHardwareBanks :many
-- Unlocks every running bank, if the hardware queue is under its line now.
update hardware_banks set unlocked_at = now()
where unlocked_at is null and starts_at <= now() and ends_at > now()
    and (select count(*) from submissions s join projects p on p.id = s.project_id
         where s.status = 'pending' and p.hardware) < unlock_below
returning *;

-- name: HardwareBankHalves :one
-- A reviewer's hardware reviews in [starts, ends): decisions made in the
-- hardware queue (hardware_queue_events), redos left out. In halves: a soft
-- reject (a hard one its check softened too) is one, any other review two.
select count(*)::bigint as reviews,
    coalesce(sum(case when e.kind = 'rejection' and (not e.blocks_resubmit or (c.verdict is not null and c.verdict <> 'upheld')) then 1 else 2 end), 0)::bigint as halves
from ship_events e
join hardware_queue_events h on h.ship_event_id = e.id
left join hard_reject_checks c on c.ship_event_id = e.id
where e.actor_id = sqlc.arg(reviewer_id)::bigint
    and e.kind in ('approval', 'rejection', 'fraud_pass', 'final_approval', 'sent_back')
    and not e.redo
    and e.created_at >= sqlc.arg(starts) and e.created_at < sqlc.arg(ends);

-- name: GetHardwareBankClaim :one
select * from hardware_bank_claims where bank_id = $1 and reviewer_id = $2;

-- name: CreateHardwareBankClaim :one
insert into hardware_bank_claims (bank_id, reviewer_id, tickets, ledger_id)
values ($1, $2, $3, $4)
returning *;
