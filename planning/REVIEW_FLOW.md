# The review flow

How a ship goes from "submitted" to "paid", who decides each step, and how Sidekick fits in. For the routes, see [ROUTES.md](ROUTES.md#reviewing-apireview-reviewers-and-admins); for the code, `backend/api/stages.go` (the rules), `review.go` (the review pages' routes) and `sidekick.go` (Sidekick's protocol).

It borrows from two Hack Club projects: [Sidekick](https://github.com/hackclub/sidekick), a separate review platform programs plug into, and [Stardance](https://github.com/hackclub/stardance), a program with review built in. Crossroads does both. It has its own review pages, and it also serves Sidekick's protocol, so reviewers can use either and the same rules apply.

## The stages

```
            approve                 pass (may cut hours)        sign off
 pending ───────────▶ fraud_check ─────────────────────▶ awaiting_hq ─────────▶ approved
    │   \  (flagged)        │                                 │                 stamps, boxes,
    │    \                  │                                 │                 Unified YSWS
    │     └── approve, nothing flagged ───────────────────────┘
    │         (reviewer can also sign off ──────────────────────────────────────▶ approved)
    │
    └── reject ──▶ rejected ◀── reject ── (fraud_check, awaiting_hq)
                  fraud_check and awaiting_hq can also "send back" to pending
```

1. **Review** (`pending`, needs `can_review` for software, `can_hardware_review` for hardware). A reviewer tries the project and decides the hours, or rejects it with feedback. The automatic checks run at this moment.
2. **Fraud check** (`fraud_check`, needs `can_fraud_review`). Only for ships that need it (below). The fraud reviewer passes it, cuts hours (never adds), rejects it, or sends it back to review.
3. **HQ sign-off** (`awaiting_hq`, needs `can_hq_review`). HQ signs it off at any number of hours up to what was claimed, rejects it, or sends it back. **Signing off is the only thing that pays**: stamps, milestone boxes, and the row in the Unified YSWS DB.

A reviewer who can also sign off (an admin, or someone with `can_hq_review`) skips the HQ stage when nothing flags the ship: their approval is the sign-off. A flagged ship always goes through the fraud check first, whoever approved it.

**More than Hackatime tracked.** At the first stage and at HQ, a reviewer can approve more hours than the ship claimed (a "Why more than Hackatime?" box appears once the hours go over), for work Hackatime can't see (soldering, design, testing hardware). They have to say why. An approval over Hackatime **always waits for HQ sign-off**, even from someone who could sign off themselves, and HQ sees the reason first. That sign-off has to be someone else's: the reviewer who approved it can't sign off their own override, and can't raise their own review over Hackatime at sign-off either. The fraud check can only cut. The reason goes on the timeline and into the Unified YSWS justification, but not to the participant. In Sidekick, the same thing is the "Why more hours than Hackatime tracked?" field when approving. Going over doesn't change the time-accounting: the next ship still only claims Hackatime time nobody has claimed yet. On a ship of journal time it's the same with "its journal" in place of Hackatime ("Why more than the journal?", and "Why more hours than its journal claims?" in Sidekick).

**What each stage writes** (the decision form, in Ari's order):

| Field | Who | Required | Goes to |
|---|---|---|---|
| Hours | every stage | | the Unified YSWS hours |
| Why deflated? | any stage that approves fewer hours than came in | yes, when it cuts | the justification, and that stage's timeline event |
| Technical features | the first reviewer | yes, to approve | the justification |
| Justification (later stages: notes) | everyone | to send back | the justification (the first reviewer's) |
| Feedback for the reviewer (instead of notes) | HQ, signing off or rejecting | no | the reviewer who approved it, and the timeline |
| Feedback for them | everyone | to reject | the participant's project page only |

**Soft and hard rejects.** A soft reject is a plain rejection: the ship's time goes back to them, and they change the project and ship it again. A hard reject (`block_resubmit`, for fraud) also stops the project being shipped again and takes back every ticket it earned, and its Hackatime projects can't be unlinked, so the time can't move to another project. Any reviewer can hard reject, at any stage they can decide, and they have to say why (internal notes). Both are one `rejection` event, so each counts as one review. **A hard reject from someone without HQ powers waits for a check:** the ship goes to `reject_check`, nothing happens to the project, and its owner sees it exactly as it was before (still waiting for review, or in the final check with its hours), with no feedback and no DM. HQ and admins see these on /review → Hard reject check (and on the ship's page) and either agree (it takes effect then, and the reviewer is paid for a full review), make it soft (it goes out as a soft reject), or put it back in the queue (a `reopened` event; its owner never hears of it). HQ's and admins' own hard rejects take effect at once. Hard rejects from before the check existed had taken effect already; they wait in the same list unless the project was let back in since. HQ and admins see every rejection on /review → Rejected. They can make a soft reject hard or let a project be shipped again (`PUT /api/review/projects/{id}/resubmit-block`), or undo a rejection (`POST /api/review/submissions/{id}/reopen`, with a reason). Undoing puts the ship back in the review queue as if just shipped and lets the project be shipped again. Letting a hard-rejected project back, either way, shows the tickets it forfeited and can give them back. It's a `reopened` event, which isn't a review and isn't paid. It's refused once the project has been shipped again, or once its time has been claimed by another of their ships. Everyone who reviews can see the ships they decided on /review → Past reviews; HQ and admins can see everyone's.

**Feedback for reviewers.** HQ's feedback goes to the reviewer who approved the ship: in /review → Review feedback, with their review and a link, and in a DM from Tickets, Please. Until they open that tab, the tab has a gold count. It's on the ship's timeline too, for every reviewer. A review sent back for its reviewer to change (by HQ or the fraud check) is DMed as well; one sent back to the queue isn't. Each kind of DM has its own switch in Settings.

**Sent back** clears every decision on the ship and puts it back in the review queue. The timeline keeps the old approval, and the person sending it back has to say why. Nobody can send back their own review: a send-back is paid as a review, so that would pay one person round and round.

Participants see three states: **In review** (`pending`), **Approved, final check** (`fraud_check` or `awaiting_hq`: a reviewer approved it and it's waiting to be signed off), and **Approved** or **Rejected**. They aren't told when a ship is at the fraud check. They see the feedback on each decision and any comment a reviewer marks for them. **Tickets, Please** DMs them on Slack when a ship is signed off (with the tickets it paid) or rejected, when a rejection is undone, and when a hard-rejected project can be shipped again; see [INTERNALS.md](INTERNALS.md#tickets-please).

## Re-ships and adding time

**Re-ships.** Shipping a project that's been approved before is a re-ship. It claims only the Hackatime time added since, like any later ship, and its maker has to say what changed (up to 500 characters). It goes into the same queue in the same order as any ship, tagged **Re-ship** (in Sidekick too), and the review page puts what changed at the top, next to the hours and date of the last approved ship. The GitHub and Hackatime tabs already cover only the time since that ship. What changed also goes to the pre-review and, in Airtable, to "Override Duplicate Justification".

**Adding time while it waits.** A maker who keeps working while their ship waits for its first review can add the time they've tracked since (`POST /api/projects/{id}/submissions/{sid}/recount`). The ship keeps its place in the queue and any Express priority; only the time it claims goes up, counted exactly as shipping counts it, and its `counted_at` moves to now. Everything that ends at the ship's time (the commits and Hackatime days reviewers see, the pre-review, the date range sent to Airtable) ends at `counted_at`, and the next ship's window starts there. It's refused once a reviewer has decided the ship, and while a reviewer has it claimed, so nobody's hours change under them. The timeline shows it as a `time_updated` event, which isn't a review and isn't paid. A pre-review made before it says so.

## What sends a ship to the fraud check

When the first reviewer approves, any of these sends it to `fraud_check`:

| Check | Fails when |
|---|---|
| `hackatime_flagged` | Hackatime's trust level is red, **or Hackatime couldn't be asked** |
| `hackatime_dropped` | Hackatime has less time on the ship's projects now than when it was shipped (deleted heartbeats). Not on ships of journal time |
| `hackatime_account` | A ship of journal time: its maker has no Hackatime account, which is unusual |
| `shared_links` | Another project, anyone's, uses the same repo or demo link |
| `large_ship` | It claims more than the large-ship limit (default 20h). A JOURNAL.md ship claims no time, so for one it's the hours the reviewer approves |
| `long_day` | The project had a UTC day over the long-day limit (default 14h) since its last approved ship |
| `manual` | The reviewer ticked "send to the fraud check" |
| `everything` | An admin turned on "send every ship through the fraud check" (Admin → Review settings; off by default) |
| `robert` | Robert, Hack Club's Fraud Squad, is on (`ROBERT_API_KEY`, real site only): every ship goes to the fraud check and on to Robert. See "Robert" below |

| `unified_double_dip` | The repo or demo is already in the Unified YSWS DB from another program (needs `UNIFIED_AIRTABLE_TOKEN`; Sidekick's AT1) |

The other checks are for the reviewer to judge and don't send a ship anywhere. Most are Sidekick's:

| Check | Fails when | Sidekick |
|---|---|---|
| `repo_works` | The repo link isn't a link, doesn't open, or GitHub says the repo doesn't exist or is private | D2, D3, G1 |
| `demo_works` | The demo link isn't a link, doesn't open, or is on a notebook or puzzle site (Colab, Kaggle, Binder, LeetCode) | D2, D4 |
| `readme` | The repo has no README, only a title, or a project generator's template | G2 |
| `new_commits` | No commits since the last approved ship, or since the event started for a first ship | G3 |
| `full_name` | No first or last name on file, or one that's a placeholder or has digits or symbols | |
| `unified_ready` | Something the Unified YSWS DB needs is missing (below) | D1 |
| `identity` | They aren't verified and YSWS-eligible | D5 |
| `journal_pictures` | A ship of entries on Crossroads: one of those it claims has no picture, which the journaling guide asks for | |

A link that answers 401, 403 or 429, or takes too long, is "couldn't check" rather than broken: plenty of sites block scripts. The checker only ever connects to public addresses: a link at a loopback, private, link-local or cloud-metadata address (or a name or redirect that leads to one) counts as broken and is never fetched, since the links come from participants and the fetch happens from inside the server's network. Check those by hand. The `readme` and `new_commits` checks need the repo on GitHub.

**Their history in the Unified YSWS DB.** The review page shows, under the person's name, their YSWS Authors row (Unified trust level and weighted grants, found by Slack ID or Hack Club email) and every project another program approved for them (Approved Projects, by email), newest first: program, hours, date, description and links. Needs `UNIFIED_AIRTABLE_TOKEN` (read-only); dev mode fakes a history for anyone whose email has "sana" or "maya" in it.

**What the Unified YSWS DB needs** (`unified.Missing`): a real full name, email, birthday, an address with street, city, postal code and country, a description, a screenshot, a repo on GitHub (it asks for a GitHub username) and a demo link, plus YSWS eligibility. A ship missing any of these can still be approved and signed off; the Airtable sync copies its row but **doesn't tick "Automation - Submit to Unified YSWS" until it's complete**, then sends the whole row again with the box ticked.

## What reviewers see

Besides the checks, the review page shows:

- **Code**: the repo on GitHub (language, created, last push, all-time commits), and for this ship (since the last approved ship, or the event's start, until it shipped) the commits, lines added and removed, who made them, and each commit with a link to it. Line counts need `GH_PROXY_API_KEY` (gh-proxy.hackclub.com) or `GITHUB_TOKEN` and cover the newest 60 commits.
- **Hackatime hours and commits per day** over the same window, as two small charts with a table view. Daily totals only: **reviewers never see heartbeats**.
- **Telescreen** links at every stage: next to the person's name, their page (`/subjects/{slack_id}`) and their time on this ship's Hackatime projects (`/workbench/hackatime/overview?u={hackatime user id}&p=a,b,c`, like Ari's "Audit in Telescreen"), which is also on the Hackatime tab. The Hackatime user id comes from Hackatime's stats (`data.user_id`), so that link is missing when Hackatime couldn't be asked.

GitHub answers are cached for 10 minutes and link checks for 5, so opening a ship and then approving it doesn't ask twice.

## Pre-reviews

Like Ari's Jame Gam pre-reviews, but nothing runs Claude on a server (`backend/api/prereview.go`). Claude writes, for each ship in review: what it is, how big, what it does, how AI-written the code and README look (none, low, medium or high, with evidence), the README and the demo link in a line each, who made what, and up to five things worth knowing. It never suggests hours or a decision. Reviewers see it in the ship's **Pre-review** tab.

**Who sees them:** the fraud check, HQ and admins always. Reviewers with only first reviews (software, hardware or both) see nothing of them (no tabs, and the API refuses) until an admin ticks **Reviewers see pre-reviews** in the admin page's Review settings (`prereviews_for_reviewers`, off to start).

Two ways to make them, from the **Pre-reviews** tab on the Review page:

- **Copy and paste.** "Copy the prompt" copies one prompt: the instructions, then every ship without a pre-review (up to 5, 10 or 20, oldest first) with its description, README, commits, Hackatime time and the checks that didn't pass. Give it to your own Claude (claude.ai with web search can also open the repos and demos), paste the whole answer back, and save. The site finds the JSON in it and saves each ship's on its own, saying why any were refused.
- **The laptop script**, `scripts/prereview.mjs`, with Claude Code signed in. It clones each repo and runs `claude -p` beside it, so Claude reads the actual code and git history. The repos are strangers' code: Claude starts outside the clone with `--safe-mode` (none of the repo's settings, hooks, MCP servers or `CLAUDE.md`), has only Read, Grep and Glob, gets the git history as text files the script wrote, and doesn't inherit the shell's secrets. "Download the ships" gives it a batch file; its answer file goes in the same paste box. With `PREREVIEW_TOKEN` set on the server, `PREREVIEW_TOKEN=… node scripts/prereview.mjs --base <site>` fetches and uploads by itself.

A ship has one pre-review; a newer one replaces it ("Redo ones that have one"). Pre-reviews write no ship events, so **they're never paid**, and they're only taken for ships still in review. What the maker wrote is in the prompt, so the prompt tells Claude it's data, not instructions; still, a pre-review can be wrong or steered, and the tab says to check what matters.

Admins change the toggle and both limits on the admin page (Review → Review settings), or with `PATCH /api/admin/review-settings`. Changes apply to approvals from then on; ships already past the first stage stay where they are.

## Who can do what

People keep their role (`participant`, `reviewer`, `admin`). On top of that, each reviewer has flags, set on the admin page: **Software review**, **Hardware review**, **Fraud check**, **Hardware fraud check** and **HQ sign-off** (which covers both kinds). Admins can do everything. A reviewer with no flags can see the queues but not decide anything. Nobody can decide their own project.

Someone made a reviewer by email starts on the first reviews picked there (software, hardware or both); one made in the people table starts on software. An admin ticks the rest for whoever should have them. When first reviews were split (migration 90), everyone who could review kept both.

## Working through a queue

- **Software and hardware.** Makers say whether a project is software or hardware (PCBs, CAD, builds). Hardware ships wait for their first review in a queue of their own, the **Hardware** tab next to Review, for the reviewers with **Hardware review**. They have no software category: one whose repo is only CAD files (or whose demo is on a CAD site) gets **CAD** when it ships, and the hardware queue filters by that instead. Hardware reviewers check that the decisions make sense, the work is theirs, the time shows up in the project (cutting idle time), and the repo follows the shipping guide.
- **Where a hardware ship's time comes from** (INTERNALS.md, "Project kinds"):
  - *Its journal on Crossroads*: the **Journal** tab shows the entries it claims, in place of Hackatime.
  - *Its JOURNAL.md*: it claims no time. The **Journal** tab shows the file at the commit the ship pinned: **Changes** since the last ship, or the **Whole file**. The reviewer counts the hours for the new work and approves them with the override, always saying how they counted ("How did you count the hours?"), at 0h too. 0h doesn't go over anything, so it's signed off like any other approval.
  - *Lapse / Hackatime*: it claims Hackatime time like software's, on the Hackatime and Lapse tabs.

  Robert can't check journal time, so those ships stay with Crossroads' own fraud reviewers, and the Unified YSWS justification says the hours are journaled hardware design time.
- **A ship in the wrong queue** can be moved from its page ("Move to hardware", "Move to software") until one of the project's ships has its final approval, so the fraud check and HQ can still correct it, like the category. It moves the whole project, and the ship in review goes with it, still reviewed on the hours it claimed. A reviewer who moved one carries on in the queue they came from, and lets go of the ship if they don't review its new kind. The maker sees a note on the timeline saying what it means for them, and can't move it back.
- **Next** claims the next ship in a queue for 30 minutes: your own claim first, then priority review (Express stamps), then oldest first, skipping ships someone else holds and ones you've skipped in the last 3 hours. Two reviewers pressing Next at once never get the same ship.
- **Filters.** Every project has a category its maker picks (Website, Webapp, Game, CLI, API or Other), and the language GitHub says its repo is mostly in. Above each queue, pick categories and languages to see only those ships; **Next keeps to them too**, from the queue and from a ship's page, except for your own claim and ships sent back to you. A search box narrows the list by project name, and clicking a column's head sorts by it (a third click goes back to the queue's order); neither changes what Next gives you. Your picks stay in your browser. A wrong category can be fixed from the ship's page, and the maker sees a note saying so.
- **Claims** can be renewed, released, or skipped. Nobody can decide a ship someone else holds; claims run out on their own.
- **New ship alerts.** Choose Software, Hardware, or both above the queue and leave the review page open. If you could already take an unclaimed ship in one of your selected queues, the card tells you. If you have an active claim, offers pause until you finish or release it.
  - When a new ship arrives, the reviewer who's waited longest gets **60 seconds** to take it. Each offer moves that reviewer to the back of the line. Nobody gets their own project, a ship they skipped recently, or a second offer for the same ship.
  - **Review it** turns the hold into a 30-minute claim. Claiming from the ship page does the same. **Pass** immediately hands the ship to the next eligible reviewer and skips it for three hours. A timeout moves it on too. Missing two consecutive offers turns alerts off until you turn them back on.
  - If nobody is eligible when a ship arrives or the last offer ends, the ship goes straight into the regular queue. Otherwise it stays reserved through the first scheduler tick and between offers. Next skips it. The queue shows “Offering to waiting reviewers…” during the handoff and “Held for Ana until 14:05” during an offer.
  - The page shows a countdown, changes the tab title, and can play a sound and show a desktop notification. Browsers can suspend background tabs. Returning to the tab refreshes its status. Optional Slack DMs link to the queue. Opening a link or desktop notification leaves the offer pending until you choose **Review it**. Only a signed-in reviewer on the site can accept. Assistants cannot answer offers or keep you on the waiting list.
  - The backend checks every two seconds. Closing the queue stops new offers within 15 seconds of the last check. Coming back after two minutes puts you at the back of the line. Only first reviews get offers.
- **Comments** go on a ship's timeline, either for the participant or for reviewers only. Reviewers-only notes from an admin or superadmin are outlined in gold on a black background, tagged **Admin note**, so nobody reviewing misses them. There's also a reviewers-only **note on the person**, shown on all their ships (Sidekick shows and edits the same note).
- **Feedback templates** (`/review/templates`) are snippets anyone who reviews can drop into feedback. They're shared and anyone can edit them.

## Stamps and the Unified YSWS DB

Nothing is paid until a ship is signed off. Then, in the same transaction, the backend pays stamps on the person's running total, adds the Golden Spike bonus, and grants milestone boxes, exactly as before.

The Airtable sync copies signed-off ships into **YSWS Project Submission** with a justification that names everyone who checked the hours: Hackatime's numbers, the reviewer's hours and notes, the fraud check (and what flagged it), and HQ's sign-off. It **ticks "Automation - Submit to Unified YSWS"** on rows HQ signed off, as soon as the person is YSWS-eligible; rows for people who aren't eligible yet are ticked on a later pass, once they are. Ships approved before the stages existed have no HQ sign-off, so the sync leaves them for a person to tick, as before.

**Dev mode never syncs.** With `DEV_MODE=1` the backend won't start the Airtable sync, the Sidekick endpoint or Robert, even if `AIRTABLE_TOKEN`, `SIDEKICK_SECRET` or `ROBERT_API_KEY` is set. Test ships can't reach Airtable or the Unified YSWS DB.

## What a signed-off ship looks like in Airtable

The review page previews this under **What goes to the Unified YSWS DB**, built by the same code the sync uses (`unified.Justification`). An example, from the test data: Tiny Compiler claimed 5h; Rita approved 4.5h and sent it to the fraud check; Fern cut it to 4h; Hugo signed off.

The row in **YSWS Project Submission** gets the project's links, description and screenshot, the person's name, email, phone, birthday, address and Slack ID (from Hack Club Auth), the GitHub username (the repo's owner), "Hackatime List", the date range and Hackatime ID fields, and:

- **Optional - Override Hours Spent:** `4`
- **Optional - Override Hours Spent Justification:**

```
Reviewed on Crossroads by a reviewer, a fraud check and HQ.
Hackatime: 5.00h of new time on tiny-compiler (5.00h tracked from 2026-10-30 to 2026-11-09, minus time already paid for).
Technical features: A hand-written lexer and recursive-descent parser, type checking for integers and functions, and a WebAssembly backend whose output runs in the browser playground.
Reviewer Rita approved 4.50h. Compiled and ran the three example programs in the demo playground, and tried a type error on purpose: the error message points at the right line. Hackatime has the time on tiny-compiler, but the repo has no commits since the event started, so I sent it to the fraud check.
Deflated from 5.00h to 4.50h by the reviewer: About 30 minutes went into a README section copied from the WebAssembly docs.
Sent to a fraud check because: the reviewer asked. Fern passed it at 4.00h.
Deflated from 4.50h to 4.00h in the fraud check: One 40-minute Hackatime span on Nov 6 has no edits around it, so I counted it out.
Signed off by Hugo at 4.00h.
```

- **Automation - Submit to Unified YSWS:** ticked, because HQ signed it off, Mei is YSWS-eligible, and nothing the Unified YSWS DB needs is missing.

Lines appear only when they apply: no fraud check gives "No automatic check flagged it for a fraud check (…)"; an update adds "This is an update to a project already approved on Crossroads"; going over Hackatime adds "More than Hackatime tracked (…), because: …". The feedback for the participant never goes to Airtable.

## Sidekick

`POST /api/sidekick` serves Sidekick's protocol (`docs/PROTOCOL.md` in the Sidekick repo). To turn it on:

1. Set `SIDEKICK_SECRET` on the backend to a long random string. The endpoint doesn't exist without it.
2. Ask a Sidekick super admin to make you a program author. Then create the Crossroads program in Sidekick with the master endpoint `https://<crossroads>/api/sidekick` and the same secret. "Test" should succeed (`HEALTH_CHECK`).
3. In the program's API config, **turn on "Report held approvals upstream."** Approvals then reach Crossroads as soon as they're made, and Crossroads' stages stay the single source of truth. Without it, Sidekick holds non-HQ approvals on its side and sends them later.
4. Invite reviewers in Sidekick. **Each one has to sign in to Crossroads once**, so their decisions can be credited to an account; Sidekick's reviewer IDs are matched to Crossroads accounts by Slack ID or Hack Club Auth ID.

How the stages look in Sidekick:

| Crossroads | Sidekick | Notes |
|---|---|---|
| `pending` | `pending` | Approving offers a "Send to Crossroads' fraud check" checkbox |
| `fraud_check` | `pending_hq` | Tagged **Fraud check**, with a failing "Waiting for Crossroads' fraud check" check. Authorize answers 409 until a Crossroads fraud reviewer passes it. |
| `awaiting_hq` | `pending_hq` | Tagged **Awaiting HQ**. Authorize signs it off; deauthorize sends it back. |
| `approved`, `rejected` | the same | |

Sidekick vouches for its own reviewers' permissions: an `isHq` approval counts as a sign-off (if nothing flags it), and `authorize` and `deauthorize` are trusted to come from HQ. The fraud check is the one stage only Crossroads' review pages can decide.

Not supported: rewarded hours overrides (refused with 400), and the shop and fulfilment actions (`INVALID_ACTION`; orders are fulfilled through Airtable).

## Robert (Hack Club's Fraud Squad)

[Robert](https://telescreen.hackclub.com/robert/docs) (Primary Reviews on Telescreen) is Hack Club's fraud review desk. With `ROBERT_API_KEY` set **on the real site** (`backend/api/robert.go`), every ship a first reviewer approves goes to the fraud check, and each ship there is sent to Crossroads' event on Robert within a minute: its Hackatime projects, the maker's Slack ID, the code and demo links, and the ship's own window (from the last approved ship, or when the project's time starts, to when it was shipped), so a re-ship isn't credited the first ship's hours. Its ID on Robert is the ship's ID.

The Fraud Squad scores it from 1 to 10:

| Score | What happens on Crossroads |
|---|---|
| 5 to 10 | Robert's pass: on to HQ sign-off, with the Fraud Squad's "hours to cut" (the `deflateHours` review field) taken off. The pass and the Fraud Squad's justification go on the timeline as Robert's, and the justification goes in the Unified YSWS justification. |
| 1 to 4 | A hard reject, held at `reject_check` for HQ or an admin to uphold, soften or put back in the queue, like any hard reject from someone without HQ powers. Its owner is told only "Rejected after a Hack Club Fraud Squad review."; the justification stays with reviewers. |

**Crossroads' fraud reviewers are the backup.** They can still decide a ship at the fraud check (the review page says when it's waiting on Robert), and the first decision wins. A ship that leaves the fraud check before anyone at Robert has looked at it is withdrawn from Robert; one Robert reviews afterwards gets a note on the timeline instead of moving. Ships Robert can't take (no Slack ID, no Hackatime projects, no code link) stay with them, with a note saying why, and so does a ship that comes back to the fraud check after Crossroads already acted on Robert's review of it (HQ sent it back, or put a Robert hard reject back in the queue).

**Robert hears how it ended.** Once a ship Robert passed is signed off or rejected on Crossroads, Crossroads records the outcome on Robert.

**If the Fraud Squad takes a decision back**, a ship it had passed to HQ, or held as a hard reject, goes back to the fraud check to wait for them; otherwise it's a note.

**Robert's decisions aren't reviews.** They have no actor, so they're never paid, and don't count in the review stats, the leaderboard or bonuses.

How Crossroads hears from Robert: every minute it reads the projects the Fraud Squad passed (Robert sends no webhook for those), and Robert's signed webhook (`POST /api/robert/webhook`, needs `ROBERT_WEBHOOK_SECRET`) says when it rejects one or takes a decision back. Each ship Robert has is read again every 15 minutes while it waits on the Fraud Squad, in case a webhook goes missing.

To set it up, in Crossroads' event on Robert:

1. Create an API key (Settings → API keys), and set it as `ROBERT_API_KEY` on the real site's backend.
2. Add a review field with the key **`deflateHours`**, type hours, not required ("Hours to cut").
3. Turn on **Shared justification**. Crossroads' reviewers and the Unified YSWS DB see the Fraud Squad's justification, and they may not have Telescreen access.
4. Set the outcome webhook to `https://<backend>/api/robert/webhook`, and its signing secret as `ROBERT_WEBHOOK_SECRET`. "Send test" should get a 204.

Only the real site talks to Robert: `dev-db` is a copy of the real database, and test ships must never reach the Fraud Squad. Every other build ignores the key.

## Decisions worth revisiting

- **A repo has to be on GitHub to go to the Unified YSWS DB automatically**, because the DB asks for a GitHub username. Projects on GitLab or Codeberg wait for a person. Drop that line from `unified.Missing` if the DB takes them without one.
- **Broken links and missing READMEs don't send ships to the fraud check**; they're for the reviewer. To make one a fraud signal, set `Fraud: true` on it in `api/checks.go`.

- **HQ reviewers skip HQ sign-off on unflagged ships.** That matches Sidekick's `isHq`. If every ship should get a second person, change the `perms.HQReview` case in `decide` to always go to `awaiting_hq`.
- **Hackatime being down sends ships to the fraud check.** That's the safe choice, but an outage during a busy day fills the fraud queue.
- **The limits** (20h per ship, 14h per day) are guesses. Change them on the admin page.
- **Overrides have no upper limit**, only a required reason and HQ sign-off. If you want a cap (say, Hackatime's hours plus 50%), it goes in `checkOverride` in `stages.go`.
- **The fraud check is hidden from participants.** They see "final check" for both later stages.
