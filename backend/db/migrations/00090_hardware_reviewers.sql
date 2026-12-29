-- +goose Up

-- Hardware's first reviews get a permission of their own (api/stages.go), so
-- can_review is software's. Everyone who could review keeps both.
alter table users add column can_hardware_review boolean not null default false;
update users set can_hardware_review = true where can_review;

-- Which first reviews a reviewer invited by email starts on. The invites
-- already waiting were for both.
alter table role_invites
    add column can_review boolean not null default false,
    add column can_hardware_review boolean not null default false;
update role_invites set can_review = true, can_hardware_review = true where role = 'reviewer';
alter table role_invites add constraint role_invites_reviewer_kinds
    check ((role = 'reviewer') = (can_review or can_hardware_review));

-- +goose Down
alter table role_invites
    drop constraint role_invites_reviewer_kinds,
    drop column can_review,
    drop column can_hardware_review;
alter table users drop column can_hardware_review;
