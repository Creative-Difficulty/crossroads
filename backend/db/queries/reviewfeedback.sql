-- name: AddReviewFeedback :exec
insert into review_feedback (ship_event_id, submission_id, reviewer_id, feedback, technical_features, justification, maker_feedback)
values ($1, $2, $3, $4, $5, $6, $7);

-- name: ListReviewFeedback :many
-- HQ's feedback for one reviewer, latest first.
select sqlc.embed(review_feedback), projects.name as project_name, ship_events.kind as decision,
    coalesce(hq.name, '')::text as by_name
from review_feedback
join submissions on submissions.id = review_feedback.submission_id
join projects on projects.id = submissions.project_id
join ship_events on ship_events.id = review_feedback.ship_event_id
left join users hq on hq.id = ship_events.actor_id
where review_feedback.reviewer_id = $1
order by review_feedback.id desc
limit 200;

-- name: CountUnseenReviewFeedback :one
select count(*) from review_feedback where reviewer_id = $1 and seen_at is null;

-- name: MarkReviewFeedbackSeen :exec
-- Up to the latest one they were shown, so one that came in since still
-- counts as new.
update review_feedback set seen_at = now()
where reviewer_id = $1 and id <= sqlc.arg(up_to) and seen_at is null;
