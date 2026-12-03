-- +goose Up

-- What sort of project it is, for the review queue's filters: a website, a
-- web app, a game, a command-line tool, an API, or something else. Its maker
-- picks it and reviewers can fix it. Null until its maker picks one; it
-- can't be shipped without one.
--
-- repo_language is its repo's main language as GitHub says (the one with
-- the most code), asked for each time it ships. Null if it hasn't been
-- asked yet or GitHub couldn't be asked; '' if GitHub had nothing to say
-- (no code, a private repo, or not on GitHub at all).
alter table projects
    add column category text
        check (category in ('website', 'webapp', 'game', 'cli', 'api', 'other')),
    add column repo_language text;

-- +goose Down
alter table projects drop column category, drop column repo_language;
