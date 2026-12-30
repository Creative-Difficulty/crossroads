-- +goose Up

-- Hardware ships have a fraud check of their own (api/stages.go): Hack Club's
-- global fraud team doesn't take hardware, so a hardware ship at the fraud
-- check waits in the hardware fraud queue, for the reviewers an admin picks
-- here (admins can do it anyway), and never goes to Robert.
alter table users add column can_hardware_fraud_review boolean not null default false;

-- +goose Down
alter table users drop column can_hardware_fraud_review;
