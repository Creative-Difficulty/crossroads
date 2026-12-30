-- +goose Up

-- HQ's feedback for the reviewer whose review it checked
-- (api/reviewfeedback.go), given with an HQ decision. The reviewer has a list
-- of theirs on /review, and what they haven't seen yet counts on its tab.
-- The words are on the decision's event too, where every reviewer sees them.
create table review_feedback (
    id bigint generated always as identity primary key,
    ship_event_id bigint not null unique references ship_events (id), -- HQ's decision
    submission_id bigint not null references submissions (id),
    reviewer_id bigint not null references users (id), -- who it's for
    feedback text not null,
    -- The review it's about, as the reviewer wrote it: HQ can edit these on
    -- the ship, and a later review replaces them.
    technical_features text,
    justification text,
    maker_feedback text,
    created_at timestamptz not null default now(),
    seen_at timestamptz -- when they first opened the list with it in
);

create index review_feedback_reviewer on review_feedback (reviewer_id, id desc);

-- Tickets, Please DMs reviewers about that feedback, and about reviews sent
-- back for them to change. Each can be turned off on the settings page.
alter type project_dm_kind add value if not exists 'review_feedback';
alter type project_dm_kind add value if not exists 'review_sent_back';
alter table users
    add column feedback_dms_enabled boolean not null default true,
    add column sent_back_dms_enabled boolean not null default true;

-- +goose Down
alter table users
    drop column feedback_dms_enabled,
    drop column sent_back_dms_enabled;
drop table review_feedback;
-- Postgres can't drop an enum value; the two DM kinds stay, unused.
