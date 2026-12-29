-- name: GetUser :one
select * from users where id = $1;

-- name: UpsertUserFromHCA :one
insert into users (
    hca_id, slack_id, email, name, first_name, last_name, birthday, phone_number, address,
    verification_status, ysws_eligible, hca_first_name, hca_last_name
)
values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $5, $6)
on conflict (hca_id) do update set
    slack_id = excluded.slack_id,
    email = excluded.email,
    -- A name they chose themselves stays; otherwise Hack Club Auth's wins.
    name = case when users.name_customized then users.name else excluded.name end,
    hca_first_name = excluded.hca_first_name,
    hca_last_name = excluded.hca_last_name,
    -- A legal name corrected by HQ stays too; otherwise Hack Club Auth's wins.
    first_name = case when users.legal_name_customized then users.first_name else excluded.first_name end,
    last_name = case when users.legal_name_customized then users.last_name else excluded.last_name end,
    birthday = excluded.birthday,
    phone_number = excluded.phone_number,
    address = excluded.address,
    verification_status = excluded.verification_status,
    ysws_eligible = excluded.ysws_eligible
returning *;

-- name: SearchUsers :many
-- Matches part of a name or (with_email) email, or a whole Slack ID. An empty
-- query lists everyone, newest first.
select * from users
where sqlc.arg(query)::text = ''
    or name ilike '%' || sqlc.arg(query)::text || '%'
    or (sqlc.arg(with_email)::bool and email ilike '%' || sqlc.arg(query)::text || '%')
    or slack_id = sqlc.arg(query)::text
order by id desc
limit 50;

-- name: SetUserRole :one
update users set role = $2 where id = $1
returning *;

-- name: SetUserName :one
-- A name someone chose, or (customized false) the one from Hack Club Auth again.
update users set name = $2, name_customized = $3 where id = $1
returning *;

-- name: SetUserLegalName :one
-- A legal name corrected by an HQ reviewer; Hack Club Auth sign-ins leave it alone.
update users set first_name = $2, last_name = $3, legal_name_customized = true
where id = $1
returning *;

-- name: ResetUserLegalName :one
-- Back to the legal names Hack Club Auth last sent.
update users set first_name = hca_first_name, last_name = hca_last_name, legal_name_customized = false
where id = $1
returning *;

-- name: MakeProfilePublic :one
-- They've seen that profiles are public and said to go ahead (migration 65).
-- Going public again keeps when they first did.
update users set profile_public_at = coalesce(profile_public_at, now()) where id = $1
returning *;

-- name: HCAUserExists :one
-- Whether someone has signed in before: new people's names come from Slack.
select exists (select 1 from users where hca_id = $1);

-- name: SetUserSettings :one
-- The settings page's choices; a null one stays as it is.
update users
set dms_enabled = coalesce(sqlc.narg(dms_enabled), dms_enabled),
    on_landing_page = coalesce(sqlc.narg(on_landing_page), on_landing_page),
    feedback_dms_enabled = coalesce(sqlc.narg(feedback_dms_enabled), feedback_dms_enabled),
    sent_back_dms_enabled = coalesce(sqlc.narg(sent_back_dms_enabled), sent_back_dms_enabled)
where id = sqlc.arg(id)
returning *;

-- name: SetEmporiumAccess :one
-- Lets someone into the Smugglers' Emporium, or (with a null time) out again.
update users set emporium_access_at = $2, emporium_note = $3, emporium_granted_by = $4 where id = $1
returning *;

-- name: SetUserPermissions :one
update users set can_review = $2, can_fraud_review = $3, can_hq_review = $4, can_hardware_fraud_review = $5, can_hardware_review = $6 where id = $1
returning *;

-- name: GetUserByEmail :one
select * from users where lower(email) = lower(sqlc.arg(email)::text)
order by id
limit 1;

-- name: ListRoleInvites :many
select role_invites.*, users.name as invited_by_name
from role_invites
left join users on users.id = role_invites.invited_by
order by role_invites.created_at desc;

-- name: UpsertRoleInvite :one
-- Inviting an email again changes the role it'll get.
insert into role_invites (email, role, can_review, can_hardware_review, invited_by)
values (lower(sqlc.arg(email)::text), sqlc.arg(role), sqlc.arg(can_review), sqlc.arg(can_hardware_review), sqlc.arg(invited_by))
on conflict (email) do update set
    role = excluded.role,
    can_review = excluded.can_review,
    can_hardware_review = excluded.can_hardware_review,
    invited_by = excluded.invited_by,
    created_at = now()
returning *;

-- name: DeleteRoleInviteByEmail :execrows
delete from role_invites where email = lower(sqlc.arg(email)::text);

-- name: DeleteRoleInvite :execrows
delete from role_invites where id = $1;

-- name: ClaimRoleInvite :one
-- Gives someone signing in the role an admin set for their email, and uses
-- up the invite. No rows if there isn't one.
with invite as (
    delete from role_invites where email = lower(sqlc.arg(email)::text)
    returning role, can_review, can_hardware_review
)
-- A new reviewer starts on the first reviews they were invited for
-- (software, hardware or both); an admin ticks the fraud checks and HQ
-- sign-off for whoever should have them.
update users set role = invite.role, can_review = users.can_review or invite.can_review,
    can_hardware_review = users.can_hardware_review or invite.can_hardware_review
from invite
where users.id = sqlc.arg(id)
returning users.*;

-- name: SyncSuperadmins :exec
-- Makes the people with these Slack IDs superadmins, and anyone else who was
-- one an admin. main.go has the list.
update users
set role = case when slack_id = any(sqlc.arg(slack_ids)::text[]) then 'superadmin'::user_role else 'admin'::user_role end
where coalesce(slack_id = any(sqlc.arg(slack_ids)::text[]), false) <> (role = 'superadmin');

-- name: ListRiders :many
-- People who said yes to the landing page and have an approved ship, by Slack
-- ID: who its trains can carry (api/riders.go).
select distinct users.slack_id::text
from users
join projects on projects.user_id = users.id
join submissions on submissions.project_id = projects.id
where users.on_landing_page
    and users.slack_id is not null
    and submissions.status = 'approved';
