-- name: AddSlackChannelInvite :exec
-- Invites someone to a channel, unless they've been invited to it before.
insert into slack_channel_invites (slack_id, channel_id)
values ($1, $2)
on conflict (slack_id, channel_id) do nothing;

-- name: AddSlackChannelInvites :exec
-- Invites many people to a channel, leaving out anyone invited to it before.
insert into slack_channel_invites (slack_id, channel_id)
select unnest(sqlc.arg(slack_ids)::text[]), sqlc.arg(channel_id)
on conflict (slack_id, channel_id) do nothing;

-- name: ListSlackChannelInvitesToSend :many
-- Invites to a channel due a try, oldest first.
select * from slack_channel_invites
where channel_id = $1 and invited_at is null and abandoned_at is null and next_try_at <= now()
order by id
limit 1000;

-- name: MarkSlackChannelInvited :exec
-- They're in the channel: invited, or there already.
update slack_channel_invites
set invited_at = now(), attempts = attempts + sqlc.arg(tried)::int, error = null
where id = any(sqlc.arg(ids)::bigint[]);

-- name: RetrySlackChannelInvite :exec
update slack_channel_invites set attempts = attempts + 1, error = $2, next_try_at = $3 where id = $1;

-- name: AbandonSlackChannelInvite :exec
update slack_channel_invites set attempts = attempts + 1, abandoned_at = now(), error = $2 where id = $1;

-- name: ListSlackChannelInvites :many
-- Every invite to a channel, for tests and for looking into who was added.
select * from slack_channel_invites where channel_id = $1 order by id;
