# Crossroads

## Project kinds

A project's kind (software, or hardware with its time from a journal on Crossroads, a JOURNAL.md, or Lapse / Hackatime, or not chosen yet after a reviewer moved it) is changed only through `backend/projectkind`:

- Write projects with `projectkind.Create` and `projectkind.Save`.
- `projectkind.Of(project)` gives a project's kind, and `projectkind.OfShip(s)` a ship's. Anything about a ship (checks, reviews, sync) asks the ship.

The database triggers in `backend/db/migrations/00089_hardware_journals.sql` hold the rules. Read `planning/INTERNALS.md`, "Project kinds", before changing how switching kinds, Hackatime links or journal entries work.
