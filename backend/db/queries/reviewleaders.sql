-- Tickets, Please's posts of the top reviewers (api/reviewleaders.go).

-- name: ClaimReviewLeadersPost :one
-- Claims the post due at due_at for this backend to send. No row means it's
-- been posted, or another backend claimed it in the last five minutes.
insert into review_leader_posts (due_at) values (sqlc.arg(due_at))
on conflict (due_at) do update set claimed_at = now()
    where review_leader_posts.message_ts is null
        and review_leader_posts.claimed_at < now() - interval '5 minutes'
returning due_at;

-- name: MarkReviewLeadersPosted :exec
update review_leader_posts set channel_id = sqlc.arg(channel_id), message_ts = sqlc.arg(message_ts), posted_at = now()
where due_at = sqlc.arg(due_at);
