-- +goose Up

-- Hardware projects (PCBs, CAD, builds) are reviewed in a queue of their own.
-- Their maker says so, and reviewers can move a ship that's in the wrong
-- queue. They don't have the software categories: a hardware project's
-- category is 'cad' when its repo is only CAD (worked out each time it
-- ships), and null otherwise.
alter table projects
    add column hardware boolean not null default false,
    drop constraint projects_category_check,
    add constraint projects_category_check check (
        case when hardware then category is null or category = 'cad'
        else category in ('website', 'webapp', 'game', 'cli', 'api', 'other') end
    );

-- +goose Down
alter table projects drop constraint projects_category_check;
update projects set category = null where hardware;
alter table projects
    drop column hardware,
    add constraint projects_category_check
        check (category in ('website', 'webapp', 'game', 'cli', 'api', 'other'));
