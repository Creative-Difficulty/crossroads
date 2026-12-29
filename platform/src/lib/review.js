// Shared by the review pages. The rules themselves live in the backend
// (backend/api/stages.go); this only names and explains them.

// The queues, keyed by the API's stage names: software and hardware ships
// waiting for a reviewer, then their fraud checks (Hack Club's global fraud
// team doesn't take hardware, so it has its own), then HQ sign-off, which
// holds both.
export const STAGES = {
	review: {
		label: 'Review',
		status: 'pending',
		perm: 'can_review',
		blurb: 'New software ships. Try the project and decide how many of its hours to approve.'
	},
	// The same stage as review, for hardware projects: a queue of its own,
	// with its own reviewers.
	hardware: {
		label: 'Hardware',
		status: 'pending',
		perm: 'can_hardware_review',
		blurb: 'New hardware ships: PCBs, CAD and builds. Look at what was made and decide how many of its hours to approve.'
	},
	fraud: {
		label: 'Fraud check',
		status: 'fraud_check',
		perm: 'can_fraud_review',
		blurb: 'Approved software ships the automatic checks flagged. Pass them, cut hours, or reject them.'
	},
	// The fraud check for hardware projects, with its own reviewers.
	hardware_fraud: {
		label: 'Hardware fraud',
		status: 'fraud_check',
		perm: 'can_hardware_fraud_review',
		blurb: 'Approved hardware ships the checks flagged. Hack Club\'s fraud team doesn\'t take hardware, so this is ours: check the timelapses, the repo and the build are theirs, then pass, cut hours, or reject.'
	},
	hq: {
		label: 'HQ sign-off',
		status: 'awaiting_hq',
		perm: 'can_hq_review',
		blurb: 'The last step. Signing off pays out the tickets and sends the ship to the Unified YSWS DB.'
	}
};

export const canDecideStage = (me, stage) => !!me?.[STAGES[stage]?.perm];

// A hard reject (for fraud) stops the project being shipped again: any
// reviewer can do it, at any stage they can decide. One from someone without
// HQ powers waits for HQ or an admin to check it (backend/api/hardrejects.go)
// before it takes effect. HQ and admins see every rejection, can let a
// project be shipped again, and can undo a rejection.
export const canHardReject = (me) => Object.keys(STAGES).some((stage) => canDecideStage(me, stage));
export const canManageRejections = (me) => !!me?.can_hq_review;
// Pre-reviews (backend/api/prereview.go): the fraud check, HQ and admins,
// and base reviewers when an admin turns that on. /api/me works it out.
export const canPrereview = (me) => !!me?.can_prereview;

// Why a ship went to the fraud check (submission.fraud_reasons).
const REASONS = {
	hackatime_flagged: 'Hackatime flag',
	hackatime_dropped: 'Hackatime time went down',
	shared_links: 'Shared repo or demo',
	large_ship: 'Big ship',
	long_day: 'Very long day',
	unified_double_dip: 'Paid by another program',
	manual: 'Reviewer asked',
	hq: 'HQ sent it back',
	everything: 'All ships',
	robert: 'Fraud Squad (Robert)'
};
export const reasonLabel = (id) => REASONS[id] ?? id;

// Ship statuses as reviewers see them.
export const STATUS_LABELS = {
	pending: 'Waiting for review',
	fraud_check: 'Fraud check',
	awaiting_hq: 'Waiting for HQ',
	approved: 'Approved',
	rejected: 'Rejected',
	reject_check: 'Hard reject, being checked'
};
export const statusTone = (status) =>
	({ pending: 'info', fraud_check: 'warn', awaiting_hq: 'info', approved: 'good', rejected: 'warn', reject_check: 'warn' })[status] ?? '';

// A maker's legal name, as Hack Club Auth has it and the Unified YSWS DB gets
// it: "" if there's none on file. Review shows this, never the name they chose
// for the site, since judging whether it's real is part of reviewing.
export const legalName = (first, last) => [first, last].map((part) => part?.trim()).filter(Boolean).join(' ');

// What each timeline event says, for the timeline on the review page.
export const EVENT_LABELS = {
	comment: 'commented',
	note: 'told them', // written by Crossroads as something happened
	internal_comment: 'left an internal note',
	flagged: 'Sent to the fraud check',
	approval: 'approved',
	fraud_pass: 'passed the fraud check',
	sent_back: 'sent it back to review',
	final_approval: 'signed off',
	rejection: 'rejected it',
	reopened: 'undid the rejection and put it back in review',
	time_updated: 'added time since shipping, for a new total of'
};
// A rejection that stopped the project being shipped again.
export const eventLabel = (ev) => (ev.kind === 'rejection' && ev.blocks_resubmit ? 'hard rejected it: it can\'t be shipped again' : (EVENT_LABELS[ev.kind] ?? ev.kind));

// "14:05" in the viewer's time.
export const time = (iso) => new Date(iso).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' });

// Hours typed by a reviewer → whole seconds, capped at max.
// The hours field works in hundredths of an hour, so a number that rounds to
// one of the exact amounts given (the claim, or what the last stage approved)
// means all of it, not a few seconds more or less. So does a number typed to
// a tenth that matches one shown to a tenth: "3.7" for Hackatime's "3.7h" is
// all of 3.72h, not a cut of a minute.
export const fromHours = (h, ...exact) => {
	const hundredths = Math.round(Number(h) * 100);
	const tenths = hundredths % 10 === 0 ? hundredths / 10 : null;
	const means = (s) => Math.round(s / 36) === hundredths || (tenths != null && Math.round(s / 360) === tenths);
	return exact.find((s) => s != null && means(s)) ?? Math.round(Number(h) * 3600);
};
// A cut too small to show in tenths of an hour, in minutes: "2 min", not "0.0h".
export const cutText = (s) => (s < 360 ? `${Math.max(1, Math.round(s / 60))} min` : `${Math.round(s / 360) / 10}h`);
export const toSeconds = (h, max) => Math.max(0, Math.min(fromHours(h, max), max));
export const toHours = (s) => Math.round(s / 36) / 100;
