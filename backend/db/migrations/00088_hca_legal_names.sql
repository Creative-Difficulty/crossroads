-- +goose Up

-- The legal names Hack Club Auth last sent, so an HQ correction can be undone
-- back to them without waiting for the person to sign in again.
alter table users
    add column hca_first_name text not null default '',
    add column hca_last_name text not null default '';
update users set hca_first_name = first_name, hca_last_name = last_name
where hca_first_name = '' and hca_last_name = '';

-- +goose Down
alter table users drop column hca_first_name, drop column hca_last_name;
