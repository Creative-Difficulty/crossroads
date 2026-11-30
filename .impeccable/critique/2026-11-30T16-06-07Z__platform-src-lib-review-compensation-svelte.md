---
target: reviewer compensation UI (new changes)
total_score: 26
max_score: 40
na_heuristics: 
p0_count: 0
p1_count: 3
target_identity: "file:/home/max/Documents/git repos/crossroads/platform/src/lib/review/Compensation.svelte"
target_fingerprint: "sha256:df1f6d268b4005d18a03896b70339f4a9d9b819f5709262b2cad8b8d5ef4d744"
target_path: /home/max/Documents/git repos/crossroads/platform/src/lib/review/Compensation.svelte
timestamp: 2026-11-30T16-06-07Z
slug: platform-src-lib-review-compensation-svelte
---
Method: dual-agent (A: design review · B: detector + browser evidence)
Scope: Compensation.svelte (primary), invoices/[id]/+page.svelte, admin/ReviewerPay.svelte, review/HardRejectChecks.svelte, review/HardRejectActions.svelte.

## Design Health Score: 26/40 (Acceptable)
1 Visibility 3 (no "when does payment land"); 2 Real world 3 ("Darker is more reviews" backwards on dark theme); 3 Control 2 (hard-reject Agree one irreversible click; contractor checkbox writes instantly; trials can't be failed); 4 Consistency 2 (Unpaid/Owed, Waiting to be paid/Due, ISO vs long dates); 5 Error prevention 2 (Dollars selectable then refused); 6 Recognition 3 (explanations in title tooltips); 7 Efficiency 3 (no sort/filter on reviewers table); 8 Minimalist 3; 9 Error recovery 2 (admin errors far from control); 10 Help 3 (#crossroads-railyard not a link).

## Design Specificity
Content is product-specific; visual forms generic (GitHub graph, big-number label, system-ui invoice). Detector: 0 findings across 5 files. Overlay: skipped (no interactive browser); evidence from headless Chrome/CDP screenshots.

## Priority Issues
1. [P1] Dollars radio stays checked for non-contractors while they're paid in tickets; red role=alert for info. Fix: disable Dollars when !usd_enabled with muted linked hint. (harden)
2. [P1] Calendar: tooltip clipped by .cal overflow-x:auto (date line cut, top rows hidden); light cells 1.8–2.3:1 vs card (<3:1), empty ~1.1:1; paid vs unpaid by color only; mixed day shows fully orange silently. Fix: tooltip outside scroller + flip for top rows; raise low steps ≥3:1; Less→More scale; unpaid glyph; text summary. (polish)
3. [P1] HardRejectActions "Agree" one click, irreversible (blocks minor's project, takes tickets, DMs); consequences only in title. Fix: confirm naming project/maker + visible consequence text. (harden)
4. [P2] Headline wrong: trial_check shows "0 tickets" under congrats; "Unpaid"/"paid in tickets" wording; contractor's Invoice button below the fold. Fix: lead with pending 45; relabel "Earned, not paid yet" + ETA; move invoice CTA into summary. (layout)
5. [P2] 390px: invoices table 609px in 358px card, page overflow clipped → Status + Cancel unreachable; invoice paper inherits global text-shadow (app.css:80); calendar opens at oldest end, today clipped 1px. Fix: scroll wrapper/stacked rows; reset text-shadow on .invoice; scroll calendar to today. (adapt)

## Persona Red Flags
Alex: 10-col table no sort/owed filter; contractor toggle no confirm; no trial fail; messages off-screen. Sam: ~120 inert calendar buttons in tab order; tabs lack tabpanel/arrow keys; title-only explanations. Jordan: "fixes" (=locks), "opens up", "Nice."; soft/hard reject undefined; locked state lacks next-step button.

## Minor
Hard-reject time printed twice (HardRejectChecks.svelte:46); window.open after await may be popup-blocked; crunch invoice lines unlabeled; crunch not marked on calendar; 16-week empty calendar for new reviewers; heavy pay bar when empty; dev-login 400 + favicon 404 (out of scope).

## Questions
Should tickets reviewers see "Unpaid" at all if auto-pay settles daily? What happens on a bad trial? Is a streak calendar the right picture for pay vs an earned→invoiced→paid bar?
