<script>
	// One ship, at whatever stage it's at: claim it, read the evidence and the
	// timeline, and decide. Every decision sends the stage this page loaded,
	// so a ship that moved on in the meantime is refused instead of decided
	// at the wrong stage.
	import { onMount, untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api, get, peek } from '#lib/api.js';
	import { session, isAdmin } from '#lib/session.svelte.js';
	import { hours, clock, cutSeconds, date, slackProfile, timeSource } from '#lib/format.js';
	import HardRejectActions from '#lib/review/HardRejectActions.svelte';
	import LegalName from '#lib/review/LegalName.svelte';
	import { STAGES, canDecideStage, canHardReject, canManageRejections, reasonLabel, STATUS_LABELS, statusTone, EVENT_LABELS, eventLabel, time, toSeconds, toHours, fromHours, cutText, legalName } from '#lib/review.js';
	import RejectionControls from '#lib/review/RejectionControls.svelte';
	import FixLinks from '#lib/review/FixLinks.svelte';
	import ExcellenceAward from '#lib/review/ExcellenceAward.svelte';
	import CategoryPicker from '#lib/review/CategoryPicker.svelte';
	import { nextFilters, filtering } from '#lib/review/filters.svelte.js';
	import UnifiedHistory from '#lib/review/UnifiedHistory.svelte';
	import PrereviewPanel from '#lib/review/PrereviewPanel.svelte';
	import GitHubPanel from '#lib/review/GitHubPanel.svelte';
	import HackatimePanel from '#lib/review/HackatimePanel.svelte';
	import LapsePanel from '#lib/review/LapsePanel.svelte';
	import HardwarePanel from '#lib/review/HardwarePanel.svelte';
	import JournalMdPanel from '#lib/review/JournalMdPanel.svelte';
	import JournalEntry from '#lib/JournalEntry.svelte';
	import { usage, track } from '#lib/usage.js';

	// The page comes in two parts.
	//   core: what the database knows: the ship, the project, the timeline, the
	//     claim. It comes back at once, and is asked again after every action.
	//   evidence: the checks, Hackatime, GitHub and the Unified YSWS DB. Those
	//     ask outside services, and the answer waits for the slowest of them,
	//     so it's asked for once per ship (and again when a link is fixed) and
	//     filled in when it comes.
	// Both start from the last answers, if this ship has been opened (or its
	// link pointed at) before.
	const EVIDENCE = ['checks', 'projects_sharing_links', 'hackatime', 'hackatime_error', 'github', 'github_error', 'unified_records', 'unified_person', 'unified_person_error', 'days', 'commit_seconds', 'after_last_commit_seconds', 'commit_time_error', 'window_start', 'telescreen_hackatime_url', 'lapse', 'hardware'];
	const NO_EVIDENCE = { ...Object.fromEntries(EVIDENCE.map((k) => [k, null])), checks: [], projects_sharing_links: [], days: [] };
	const only = (from, keep) => Object.fromEntries(Object.entries(from).filter(([k]) => EVIDENCE.includes(k) === keep));
	const corePath = (id) => `/review/submissions/${id}?evidence=0`;
	const fullPath = (id) => `/review/submissions/${id}`;
	let core = $state(null);
	let evidence = $state(null); // { ship, fields, fresh }: fresh once this visit has run the checks
	const hasEvidence = $derived(!!core && !!evidence && evidence.ship === core.submission.id);
	const d = $derived(core ? { ...NO_EVIDENCE, ...(hasEvidence ? evidence.fields : {}), ...only(core, false) } : null);
	let gathering = $state(false);
	let evidenceError = $state('');
	// There's no evidence to show yet: say so, rather than show "no data".
	const waiting = $derived(!hasEvidence && !evidenceError);
	// The checks on screen were run for this visit. Approving needs that: not
	// checks remembered from an earlier look at the ship, and not an empty
	// list because they couldn't be run.
	const checked = $derived(hasEvidence && evidence.fresh && !evidenceError);
	let error = $state('');
	let templates = $state([]);

	// The decision form.
	let action = $state('approve');
	// Moving the ship to another stage or person, which tells its owner nothing.
	const sendingOn = $derived(action === 'send_back' || action === 'send_back_queue' || action === 'fraud_check');
	let approvedHours = $state(0);
	let feedback = $state('');
	let notes = $state('');
	let reviewerFeedback = $state(''); // HQ's, for the reviewer who approved it
	// Ticked by default: a reviewer unticks it to skip the fraud check.
	let sendToFraud = $state(true);
	// Approving more hours than Hackatime tracked, with a reason.
	let overrideReason = $state('');
	// As on Ari: the technical features that account for the hours, and why
	// a stage approved fewer hours than came in.
	let technicalFeatures = $state('');
	let deflationReason = $state('');
	// Time cut while watching the timelapses (LapsePanel): stretches of them in
	// real time, taken off the hours as they're made and added to why the
	// hours were deflated. Kept in this browser for the ship at this stage
	// until the decision goes in, so a reload doesn't lose them.
	let lapseCuts = $state([]);
	const cutsKey = (ship, at) => `crossroads.lapse-cuts.${ship}.${at}`;
	const cutLength = (list) => list.reduce((n, c) => n + cutSeconds(c), 0);
	function storedCuts(ship, at) {
		try {
			const list = JSON.parse(localStorage.getItem(cutsKey(ship, at)) ?? '[]');
			return Array.isArray(list) ? list : [];
		} catch {
			return [];
		}
	}
	function setLapseCuts(next) {
		const change = cutLength(next) - cutLength(lapseCuts);
		lapseCuts = next;
		try {
			if (next.length) localStorage.setItem(cutsKey(sub.id, stage), JSON.stringify(next));
			else localStorage.removeItem(cutsKey(sub.id, stage));
		} catch {
			// Private browsing: they last until the page closes.
		}
		if (change) approvedHours = toHours(Math.max(0, askedSeconds - change));
	}
	// The cuts as they go into the deflation reason.
	const lapseCutText = $derived(
		lapseCuts.length
			? 'Cut while watching the timelapses: ' +
					[...lapseCuts]
						.sort((x, y) => x.name.localeCompare(y.name) || (x.estimate ? 1 : 0) - (y.estimate ? 1 : 0) || x.from - y.from)
						.map((c) => `"${c.name}" ${c.estimate ? 'overall' : `${clock(c.from)}–${clock(c.to)}`} (${clock(cutSeconds(c))}${c.reason ? `, ${c.reason}` : ''})`)
						.join('; ') +
					'.'
			: ''
	);
	// What earlier stages cut while watching: their cuts aren't kept, only
	// what they wrote, so the Lapse tab says it to whoever watches next.
	const lapseCutBefore = $derived(
		(d?.events ?? [])
			.filter((e) => e.submission_id === sub?.id && e.deflation_reason?.includes('Cut while watching the timelapses: '))
			.map((e) => ({ id: e.id, name: e.actor?.name, text: e.deflation_reason.slice(e.deflation_reason.indexOf('Cut while watching the timelapses: ') + 35) }))
	);
	// HQ: changing the first review as it signs off.
	let editing = $state(false);
	let editFeatures = $state('');
	let editJustification = $state('');
	// What the form was last filled in for, and the hours it started from, so
	// reloads (after a claim, say) don't overwrite what's been typed since.
	let filledFor = null;
	let filledHours = null;
	let busy = $state(false);
	let formError = $state('');
	let result = $state(null);
	// Whether the ship was a hardware one when this page opened it, for which
	// queue Next and the way back go to (see queueStage).
	let openedAs = $state(null); // { ship, hardware }

	let claimError = $state('');
	let comment = $state({ message: '', internal: true });
	// The description shows three lines; a longer one opens in full.
	let descEl = $state();
	let descClipped = $state(false);
	let descDialog;
	$effect(() => {
		d?.project.description;
		if (!descEl) return;
		const check = () => (descClipped = descEl.scrollHeight > descEl.clientHeight + 1);
		check();
		const watch = new ResizeObserver(check);
		watch.observe(descEl);
		return () => watch.disconnect();
	});
	let commentError = $state('');
	let noteDraft = $state(null); // null when not editing the reviewer note
	let noteError = $state('');

	const id = $derived(page.params.id);
	const sub = $derived(d?.submission);
	// A journal ship (a hardware project's, unless it tracks time with Lapse /
	// Hackatime) claims journal time, not Hackatime time.
	const journalShip = $derived(!!sub?.journal);
	const claimedBy = $derived(journalShip ? 'its journal claims' : 'Hackatime tracked');
	// A JOURNAL.md ship claims no time: the reviewer counts the hours in it.
	const journalMdShip = $derived(!!sub?.journal_md);
	// A rejected ship's entries are its maker's again, to change, delete or
	// ship: it only has the ones they left alone.
	const entriesGone = $derived(sub?.status === 'rejected' && (d.journal ?? []).reduce((t, e) => t + e.seconds, 0) !== sub.new_seconds);
	// Where this ship's time came from, and where its project's comes from
	// now (null: a reviewer moved it to hardware and its maker hasn't picked).
	const shipSource = $derived(journalMdShip ? 'journal_md' : journalShip ? 'crossroads' : 'hackatime');
	const projectSource = $derived(d?.project?.hardware ? d.project.journal_mode : 'hackatime');
	const stage = $derived(d?.stage || null); // review, fraud, hq; null once decided
	// Its project was paid for time tracked the other way (a reviewer moved it,
	// or it's from before journals), so the same work can be claimed again.
	const paidOtherWay = $derived(stage && d.project.submissions.some((s) => s.journal !== sub.journal && s.status === 'approved' && s.approved_seconds > 0));
	const mine = $derived(d?.claim && d.claim.user_id === session.me.id);
	// This ship's own events since it was last sent back: what the current
	// approval chain is made of.
	const shipEvents = $derived.by(() => {
		if (!d) return [];
		const evs = d.events.filter((e) => e.submission_id === sub.id);
		const lastBack = evs.findLastIndex((e) => e.kind === 'sent_back' || e.kind === 'reopened');
		return evs.slice(lastBack + 1);
	});
	const approval = $derived(shipEvents.findLast((e) => e.kind === 'approval'));
	// Sent back to the reviewer who approved it, to change their review:
	// the send-back that says why, and the approval it undid.
	const returnedBy = $derived.by(() => {
		if (!sub?.returned_to || !d) return null;
		return d.events.findLast((e) => e.submission_id === sub.id && e.kind === 'sent_back') ?? null;
	});
	const returnedApproval = $derived.by(() => {
		if (!returnedBy) return null;
		return d.events.findLast((e) => e.submission_id === sub.id && e.kind === 'approval' && e.id < returnedBy.id) ?? null;
	});
	const FROM = { fraud_check: 'the fraud check', awaiting_hq: 'HQ sign-off' };
	// Who "Back to review" returns it to.
	const approvedBy = $derived(approval?.actor?.name ?? 'the reviewer');
	// HQ writes feedback for that reviewer where other stages have notes. Not
	// on their own review, and a hard reject still needs its reason as well.
	const givesFeedback = $derived(stage === 'hq' && !sendingOn && !!approval?.actor && approval.actor.id !== session.me.id);
	const showNotes = $derived(!givesFeedback || action === 'hard_reject');
	const fraudPass = $derived(shipEvents.findLast((e) => e.kind === 'fraud_pass'));
	// The maker as Hack Club Auth has them, which is what the Unified YSWS DB
	// gets: "" if there's no name on file.
	const makerName = $derived(d ? legalName(d.user.first_name, d.user.last_name) : '');
	const failing = $derived(d?.checks.filter((c) => c.status !== 'pass') ?? []);
	const passing = $derived(d?.checks.filter((c) => c.status === 'pass') ?? []);
	// The shared-links check's summary names the other projects' makers by the
	// names they chose, since it also goes to AI pre-reviews and Sidekick. Here
	// they're named as everywhere else in review: as Hack Club Auth has them.
	function checkSummary(c) {
		const shared = d.projects_sharing_links;
		if (c.id !== 'shared_links' || !shared?.length) return c.summary;
		const by = shared.map((s) => `"${s.name}" by ${legalName(s.first_name, s.last_name) || 'someone with no name on file'}`);
		return `Also used by ${by.join(', ')}. A copied project, or one project split up to be paid twice?`;
	}
	// How much of the time Hackatime has now it logged as AI coding, as a
	// rounded percentage. Over AI_LIMIT, the rail shows it in red.
	const AI_LIMIT = 30;
	const aiShare = $derived(d?.hackatime?.ai_seconds != null && d.hackatime.seconds > 0 ? Math.round((d.hackatime.ai_seconds * 100) / d.hackatime.seconds) : null);
	// The most hours this stage can approve.
	const maxSeconds = $derived(!sub ? 0 : stage === 'fraud' ? sub.approved_seconds : sub.new_seconds);
	// The fraud check can only cut, so only the first review and HQ can go over.
	const canOverride = $derived(stage === 'review' || stage === 'hq');
	// Going over Hackatime is always allowed where it can be; the reason box
	// appears once the hours go over.
	const overriding = $derived(canOverride);
	// What came in to this stage, and the hours typed, in seconds.
	const incoming = $derived(!sub ? 0 : stage === 'review' ? sub.new_seconds : (sub.approved_seconds ?? sub.new_seconds));
	const askedSeconds = $derived(!sub ? 0 : fromHours(approvedHours, incoming, sub.new_seconds));
	const goingOver = $derived(canOverride && !!sub && askedSeconds > sub.new_seconds);
	// A JOURNAL.md ship claims nothing, so its reviewer always says how they
	// counted, 0h too.
	const needsReason = $derived(goingOver || (stage === 'review' && journalMdShip));
	// How many hours this approval cuts from what came in.
	const deflatedBy = $derived.by(() => {
		if (!sub || action !== 'approve') return 0;
		return Math.max(0, incoming - askedSeconds);
	});

	async function load() {
		error = '';
		const asked = id;
		try {
			const got = await get(corePath(asked));
			if (asked !== id) return; // they've moved on to another ship
			core = got;
			if (openedAs?.ship !== core.submission.id) openedAs = { ship: core.submission.id, hardware: core.project.hardware };
			const start = core.stage === 'review' ? core.submission.new_seconds : (core.submission.approved_seconds ?? core.submission.new_seconds);
			const back = core.events.findLast((e) => e.submission_id === core.submission.id && e.kind === 'sent_back');
			const decided = core.events.findLast((e) => e.submission_id === core.submission.id && !['comment', 'internal_comment', 'note', 'time_updated'].includes(e.kind));
			const now = `${core.submission.id} ${core.stage} ${decided?.id}`;
			// Time its maker added meanwhile only changes the hours.
			if (filledFor !== now || filledHours !== start) approvedHours = toHours(start);
			filledHours = start;
			if (filledFor === now) return;
			filledFor = now;
			// At HQ, a reviewer's override carries over until HQ changes it. Why a
			// JOURNAL.md shows 0h doesn't: more needs a reason of its own.
			overrideReason = core.stage === 'hq' && core.submission.approved_seconds > core.submission.new_seconds ? (core.submission.override_reason ?? '') : '';
			// Sent back to change: start from the review it was.
			if (core.stage === 'review' && core.submission.returned_to) {
				const before = core.events.findLast((e) => e.submission_id === core.submission.id && e.kind === 'approval' && (!back || e.id < back.id));
				technicalFeatures = core.submission.technical_features ?? '';
				notes = core.submission.internal_notes ?? '';
				overrideReason = core.submission.override_reason ?? '';
				if (before) {
					if (before.seconds != null) approvedHours = toHours(before.seconds);
					feedback = before.message ?? '';
					deflationReason = before.deflation_reason ?? '';
				}
			}
			// Cuts made while watching, before a reload, come off again.
			lapseCuts = storedCuts(core.submission.id, core.stage);
			if (lapseCuts.length) approvedHours = toHours(Math.max(0, fromHours(approvedHours, start) - cutLength(lapseCuts)));
		} catch (e) {
			if (asked === id) error = e.message;
		}
	}
	// Asks the outside services. The page is already showing by then.
	async function gather() {
		const asked = id;
		gathering = true;
		evidenceError = '';
		// What's on screen is from before, until this answers.
		if (evidence) evidence = { ...evidence, fresh: false };
		try {
			const full = await get(fullPath(asked));
			if (asked !== id) return;
			evidence = { ship: full.submission.id, fields: only(full, true), fresh: true };
		} catch (e) {
			if (asked === id) evidenceError = e.message;
		} finally {
			if (asked === id) gathering = false;
		}
	}
	// After a link is fixed, the checks on it have to run again.
	const reloadAll = () => Promise.all([load(), gather()]);
	$effect(() => {
		id;
		result = null;
		action = 'approve';
		feedback = notes = reviewerFeedback = '';
		sendToFraud = true;
		overrideReason = technicalFeatures = deflationReason = '';
		lapseCuts = [];
		editing = false;
		filledFor = null;
		tab = 'checks';
		// What's known about this ship already, then both halves afresh.
		const before = peek(fullPath(id));
		core = peek(corePath(id)) ?? null;
		evidence = before ? { ship: before.submission.id, fields: only(before, true), fresh: false } : null;
		// Untracked: this runs when the ship changes, not whenever something
		// the two requests happen to read does.
		untrack(() => {
			load();
			gather();
		});
	});
	onMount(() => {
		get('/review/templates').then((t) => (templates = t)).catch(() => {});
	});

	async function claim() {
		claimError = '';
		try {
			await api('POST', `/review/submissions/${id}/claim`);
			await load();
		} catch (e) {
			claimError = e.message;
		}
	}
	async function release() {
		claimError = '';
		try {
			await api('DELETE', `/review/submissions/${id}/claim`);
			await load();
		} catch (e) {
			claimError = e.message;
		}
	}
	async function skip() {
		claimError = '';
		try {
			await api('POST', `/review/submissions/${id}/skip`);
			goto(`/review?stage=${queueStage}`);
		} catch (e) {
			claimError = e.message;
		}
	}

	let nextMsg = $state('');
	let moving = $state(false);
	// The queue this page belongs to: the ship's stage if you can decide it,
	// or else the stage you just decided it at (a fraud reviewer who passed it
	// goes back to the fraud queue, not HQ's). Hardware ships wait in a queue
	// of their own: the one it was in when the page opened it, so a reviewer
	// who moves it to the other queue carries on in theirs.
	const queueStage = $derived.by(() => {
		const s = (d?.can_decide && stage) || result?.stage || stage || 'review';
		if (openedAs?.hardware && s === 'review') return 'hardware';
		if (openedAs?.hardware && s === 'fraud') return 'hardware_fraud';
		return s;
	});
	// Next review: skip this ship if it's still waiting for you (so the queue
	// doesn't hand it straight back), then claim the next one.
	async function nextReview() {
		moving = true;
		nextMsg = claimError = '';
		const s = queueStage;
		try {
			if (stage && d.can_decide && !result) await api('POST', `/review/submissions/${id}/skip`);
			const res = await api('POST', '/review/next', { stage: s, ...nextFilters(s) });
			if (res) goto(`/review/${res.submission_id}`);
			else nextMsg = `Nothing left in the ${STAGES[s].label.toLowerCase()} queue for you${filtering(s) ? " in the categories and languages you've picked" : ''}.`;
		} catch (e) {
			nextMsg = e.message;
		} finally {
			moving = false;
		}
	}

	// The details under the summary, in tabs: the checks and notes first,
	// then the pre-review, GitHub and Hackatime (a hardware ship's journal
	// instead, or as well when it carries Hackatime time from before
	// journals). Each ship opens on the first. The pre-review tab only for
	// those an admin lets see them.
	// Lapse: for hardware whose time is Hackatime's, and any ship with timelapses.
	// Hardware: the repo's design files, Fabricate's checklist and the BOM.
	const ALL_TABS = [['checks', 'Checks & notes'], ['prereview', 'Pre-review'], ['hardware', 'Hardware'], ['github', 'GitHub'], ['hackatime', 'Hackatime'], ['journal', 'Journal'], ['lapse', 'Lapse']];
	const shows = $derived({
		prereview: d?.prereviews_visible,
		hardware: d?.project?.hardware,
		hackatime: !journalShip,
		journal: journalShip,
		lapse: (d?.project?.hardware && !journalShip) || d?.lapse?.timelapses?.length
	});
	const TABS = $derived(ALL_TABS.filter(([key]) => !(key in shows) || shows[key]));
	const AI_COUNTS = { none: 'no AI seen', low: 'a little AI', medium: 'some AI', high: 'mostly AI' };
	let tab = $state('checks');
	// On the Lapse tab with timelapses to watch, the project above folds into
	// one line, so the videos get the room. Opening it lasts until the tab changes.
	let projectOpen = $state(false);
	const foldable = $derived(tab === 'lapse' && !!d?.lapse?.timelapses?.length);
	$effect(() => {
		tab;
		projectOpen = false;
	});
	// Arrow keys move between tabs, as tablists do.
	function tabKeys(e) {
		const keys = TABS.map(([key]) => key);
		const step = e.key === 'ArrowRight' ? 1 : e.key === 'ArrowLeft' ? -1 : 0;
		if (!step) return;
		e.preventDefault();
		tab = keys[(keys.indexOf(tab) + step + keys.length) % keys.length];
		document.getElementById(`tab-${tab}`)?.focus();
	}

	// Three looks for this page: the site's own, and calmer dark and light
	// ones. Remembered in this browser only.
	const THEMES = [['crossroads', 'Crossroads'], ['dark', 'Dark'], ['light', 'Light']];
	let theme = $state('crossroads');
	onMount(() => {
		try {
			const saved = localStorage.getItem('crossroads.reviewTheme');
			if (THEMES.some(([key]) => key === saved)) theme = saved;
		} catch {}
	});
	function setTheme(key) {
		theme = key;
		try {
			localStorage.setItem('crossroads.reviewTheme', key);
		} catch {}
	}

	function useTemplate(e) {
		const t = templates.find((t) => t.id === +e.currentTarget.value);
		if (t) feedback = feedback ? feedback.trimEnd() + '\n\n' + t.body : t.body;
		if (t) track('action', `template.${t.id}`, { page: 'review.ship', submission: sub.id });
		e.currentTarget.value = '';
	}

	async function decide(e) {
		e.preventDefault();
		formError = '';
		// A hard reject is a rejection that stops the project being shipped again.
		const body = { action: action === 'hard_reject' ? 'reject' : action === 'send_back_queue' ? 'send_back' : action, stage: sub.status, new_seconds: sub.new_seconds, feedback: (!sendingOn && feedback) || undefined, internal_notes: (showNotes && notes) || undefined, reviewer_feedback: (givesFeedback && reviewerFeedback) || undefined };
		if (action === 'hard_reject') body.block_resubmit = true;
		if (action === 'send_back_queue') body.to_queue = true;
		if (action === 'approve') {
			const asked = askedSeconds;
			if (!overriding && asked > maxSeconds) {
				formError = `The fraud check can only lower the hours: at most ${hours(maxSeconds)}.`;
				return;
			}
			if (stage === 'review' && !technicalFeatures.trim()) {
				formError = 'Say which technical features account for these hours.';
				return;
			}
			const reason = [deflationReason.trim(), lapseCutText].filter(Boolean).join('\n');
			if (deflatedBy > 0 && !reason) {
				formError = `Say why you're cutting ${cutText(deflatedBy)}.`;
				return;
			}
			if (needsReason && !overrideReason.trim()) {
				formError = journalMdShip ? 'Say how you counted the hours in its JOURNAL.md.' : `Say why you're approving more than ${claimedBy}.`;
				return;
			}
			body.approved_seconds = overriding ? Math.max(0, asked) : toSeconds(approvedHours, maxSeconds);
			if (needsReason) body.override_reason = overrideReason.trim();
			const before = stage === 'review' ? sub.new_seconds : sub.approved_seconds;
			const cut = before - body.approved_seconds;
			// Cut time is gone for good, so make sure it's on purpose.
			if (cut > 0 && !confirm(`You're approving ${hours(body.approved_seconds)} of ${hours(before)}. The ${hours(cut)} you cut can't be shipped again. Go ahead?`)) return;
			// The hours start at 0 on a JOURNAL.md ship, which claims none to cut.
			if (cut <= 0 && !body.approved_seconds && !confirm("You're approving 0h, so this ship pays no tickets. Go ahead?")) return;
			if (stage === 'review' && sendToFraud) body.send_to_fraud = true;
			if (stage === 'review') body.technical_features = technicalFeatures.trim();
			if (deflatedBy > 0) body.deflation_reason = reason;
			if (stage === 'hq' && editing) {
				if (!editFeatures.trim()) {
					formError = 'The technical features can\'t be empty: they go to the Unified YSWS DB.';
					return;
				}
				body.technical_features = editFeatures.trim();
				body.justification = editJustification.trim();
			}
		}
		busy = true;
		try {
			result = await api('POST', `/review/submissions/${sub.id}`, body);
			result.stage = stage;
			if (action === 'approve' || action === 'reject' || action === 'hard_reject') {
				try {
					localStorage.removeItem(cutsKey(sub.id, stage));
				} catch {}
			}
			feedback = notes = reviewerFeedback = technicalFeatures = deflationReason = '';
			editing = false;
			await load();
		} catch (err) {
			formError = err.message;
			if (err.status === 409) await load();
		} finally {
			busy = false;
		}
	}

	function startEditing() {
		editFeatures = sub.technical_features ?? '';
		editJustification = sub.internal_notes ?? '';
		editing = true;
	}

	async function postComment(e) {
		e.preventDefault();
		commentError = '';
		try {
			await api('POST', `/review/submissions/${id}/comments`, comment);
			comment = { message: '', internal: comment.internal };
			await load();
		} catch (err) {
			commentError = err.message;
		}
	}

	// Admins can let the maker into the Smugglers' Emporium for a project
	// worth rewarding; the note says which.
	let emporiumBusy = $state(false);
	async function letIntoEmporium() {
		const note = `for ${d.project.name}`;
		if (!confirm(`Let ${makerName || 'them'} into the Smugglers' Emporium ${note}?`)) return;
		emporiumBusy = true;
		try {
			const r = await api('PATCH', `/admin/users/${d.user.id}`, { emporium_access: true, emporium_note: note });
			d.user.in_emporium = r.in_emporium;
			d.user.emporium_note = r.emporium_note;
		} catch (e) {
			alert(e.message);
		} finally {
			emporiumBusy = false;
		}
	}

	async function saveNote() {
		noteError = '';
		try {
			const res = await api('PUT', `/review/users/${d.user.id}/note`, { note: noteDraft });
			d.user.reviewer_note = res.note;
			noteDraft = null;
		} catch (err) {
			noteError = err.message;
		}
	}

	// What approving does at each stage, in words.
	const approveWord = $derived(stage === 'fraud' ? 'Pass' : stage === 'hq' ? 'Sign off' : 'Approve');
	const whatNext = $derived.by(() => {
		if (stage === 'review') {
			const over = overriding && Number(approvedHours) * 3600 > sub.new_seconds;
			if (sendToFraud) return 'It goes to the fraud check, then HQ.';
			if (journalMdShip && askedSeconds > d.journal_md.fraud_check_over) return `Over ${hours(d.journal_md.fraud_check_over)}, so it goes to the fraud check, then HQ.`;
			if (over && !failing.some((c) => c.fraud)) return `${journalMdShip ? 'Hours from a JOURNAL.md always wait' : `Approving more than ${claimedBy} always waits`} for HQ sign-off, even if you have it yourself. Tickets are paid then.`;
			return failing.some((c) => c.fraud)
				? 'The automatic checks flagged it, so it goes to the fraud check, then HQ.'
				: session.me.can_hq_review
					? "Unless the fraud check is on for every ship, you have HQ sign-off, so this approval is final: tickets are paid right away."
					: 'Unless the fraud check is on for every ship, it goes to HQ for sign-off. Tickets are paid then.';
		}
		if (stage === 'fraud') return 'Passing sends it to HQ for sign-off. You can only lower the hours.';
		return 'Signing off pays out the tickets and boxes, and sends the ship to the Unified YSWS DB.';
	});
</script>

{#snippet icon(state)}
	<!-- A check's state as a shape as well as a color: tick, cross, bang, question. -->
	<svg class="state {state}" viewBox="0 0 16 16" aria-hidden="true">
		{#if state === 'pass'}<path d="M3.5 8.5l3 3 6-7" />
		{:else if state === 'fail'}<path d="M4.5 4.5l7 7M11.5 4.5l-7 7" />
		{:else if state === 'warn'}<path d="M8 3.5v6M8 12.2v.3" />
		{:else}<path d="M5.8 5.8a2.3 2.3 0 1 1 3 2.2c-.6.2-.8.6-.8 1.2v.6M8 12.2v.3" />{/if}
	</svg>
{/snippet}

{#if error}
	<div class="review-page" data-theme={theme}>
		<header class="rv-bar"><a class="back" href="/review">Queue</a></header>
		<p class="callout warn" style="margin: 16px">{error}</p>
	</div>
{:else if d}
	{@const p = d.project}
	<!-- The latest earlier ship that was approved: this one's a re-ship. -->
	{@const lastApproved = p.submissions.find((s) => s.id < sub.id && s.status === 'approved')}
	{@const reship = !!lastApproved}
	{@const recounted = new Date(sub.counted_at).getTime() !== new Date(sub.submitted_at).getTime()}
	<div class="review-page" data-theme={theme} use:usage={{ page: 'review.ship', submission: sub.id }}>
		<!-- The site's nav steps aside on this page: one slim bar to get back to
		     the queue or on to the next ship. -->
		<header class="rv-bar">
			<a class="back" href="/review?stage={queueStage}">
				<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M10 3.5L5.5 8l4.5 4.5" /></svg>
				{STAGES[queueStage].label} queue
			</a>
			<span class="where muted">Ship #{id}</span>
			<span class="claim">
				{#if stage && mine && d.claim.offered}
					Held for you until {time(d.claim.expires_at)}
					<button class="link-btn" data-track="claim" onclick={claim}>Review it</button>
				{:else if stage && mine}
					Yours until {time(d.claim.expires_at)}
					<button class="link-btn" data-track="claim.renew" onclick={claim}>Renew</button>
				{:else if stage && d.claim}
					{d.claim.name} has it until {time(d.claim.expires_at)}
				{:else if stage && d.can_decide}
					<button class="btn small ghost" data-track="claim" onclick={claim}>Claim</button>
				{/if}
			</span>
			<div class="themes" role="group" aria-label="Theme">
				{#each THEMES as [key, label] (key)}
					<button aria-pressed={theme === key} data-track="theme.{key}" onclick={() => setTheme(key)}>{label}</button>
				{/each}
			</div>
			<button class="btn small primary" data-track="next-review" onclick={nextReview} disabled={moving} title={stage && d.can_decide && !result ? 'Skips this ship for 3 hours and opens the next one' : ''}>
				{moving ? 'Finding one…' : 'Next review'}
				<svg viewBox="0 0 16 16" aria-hidden="true"><path d="M6 3.5L10.5 8 6 12.5" /></svg>
			</button>
		</header>
		<!-- Once it's decided, the saved message says it instead. -->
		{#if claimError || (nextMsg && !result)}
			<p class="notice small" role="status">{claimError || nextMsg}</p>
		{/if}

		<div class="body">
			<!-- What a reviewer needs for every ship, always in view. -->
			<section class="base" class:folded={foldable && !projectOpen} aria-label="The project" data-track-view="project">
				{#if foldable}
					<div class="fold-bar">
						{#if !projectOpen}
							<strong class="fold-name">{p.name}</strong>
							<span class="badge {statusTone(sub.status)}">{STATUS_LABELS[sub.status] ?? sub.status}</span>
							{#if reship}<span class="badge">Re-ship</span>{/if}
							{#if !waiting && !evidenceError}<span class="small muted">{failing.length ? `${failing.length} check${failing.length === 1 ? '' : 's'} to look at` : 'All checks passed'}</span>{/if}
						{/if}
						<button class="btn small ghost fold-toggle" aria-expanded={projectOpen} data-track="project-info" onclick={() => (projectOpen = !projectOpen)}>
							{projectOpen ? 'Hide project info' : 'Project info'}
							<svg viewBox="0 0 16 16" aria-hidden="true"><path d={projectOpen ? 'M3.5 10L8 5.5l4.5 4.5' : 'M3.5 6L8 10.5 12.5 6'} /></svg>
						</button>
					</div>
				{/if}
				{#if p.screenshot_url}
					<a class="shot" href={p.screenshot_url} target="_blank" rel="noreferrer" data-track="screenshot"><img src={p.screenshot_url} alt="Screenshot of {p.name}" /></a>
				{/if}
				<div class="summary">
					<div class="title-row">
						<h1>{p.name}</h1>
						<span class="badge {statusTone(sub.status)}">{STATUS_LABELS[sub.status] ?? sub.status}</span>
						{#if reship}<span class="badge">Re-ship</span>{/if}
					</div>
					<CategoryPicker project={p} editable={d.user.id !== session.me.id} hasJournal={!!d.journal?.length} onsaved={reloadAll} />
					<button class="description" class:clipped={descClipped} bind:this={descEl} data-track="read-description" onclick={() => descClipped && descDialog.showModal()} tabindex={descClipped ? 0 : -1} aria-label={descClipped ? 'Read the whole description' : undefined}>{p.description}</button>
					{#if descClipped}<button class="link-btn small read-all" data-track="read-description" onclick={() => descDialog.showModal()}>Read it all</button>{/if}
					<dialog class="desc-dialog" bind:this={descDialog} aria-labelledby="desc-title">
						<h2 id="desc-title">{p.name}</h2>
						<p class="desc-full">{p.description}</p>
						<div class="row"><button class="btn small" onclick={() => descDialog.close()}>Close</button></div>
					</dialog>
					{#if reship}
						<div class="ship-notes small">
							<strong>Re-ship.</strong> Last approved for {hours(lastApproved.approved_seconds)} (shipped {date(lastApproved.submitted_at)}); {journalMdShip ? 'count only the work since' : timeSource(lastApproved) === timeSource(sub) ? 'this one claims only the time since' : `that time came from ${timeSource(lastApproved)}, this one's comes from ${timeSource(sub)}`}.
							{#if sub.changes}<br /><strong>What changed:</strong> {sub.changes}{/if}
						</div>
					{/if}
					{#if sub.notes_for_reviewers}
						<div class="ship-notes small"><strong>Maker's notes:</strong> {sub.notes_for_reviewers}</div>
					{/if}
					<div class="links">
						{#if p.demo_url}<a class="btn small primary" href={p.demo_url} target="_blank" rel="noreferrer" data-track="demo">Try the demo</a>{/if}
						{#if p.repo_url}<a class="btn small ghost" href={p.repo_url} target="_blank" rel="noreferrer" data-track="repo">Repo</a>{/if}
						{#if p.hardware && d.hardware?.fart_url}<a class="btn small ghost" href={d.hardware.fart_url} target="_blank" rel="noopener noreferrer" data-track="hw.fart">Open in FART</a>{/if}
						<span class="muted small">shipped {date(sub.submitted_at)}{#if recounted}, time added {date(sub.counted_at)}{/if}</span>
						{#if d.user.id !== session.me.id}<FixLinks project={p} user={d.user} canEditName={session.me.can_hq_review} onsaved={reloadAll} />{/if}
						<!-- Hard-rejected projects can't be featured, and nobody awards their own. -->
						{#if d.excellence || (d.user.id !== session.me.id && !d.resubmit_block)}<ExcellenceAward project={p} bind:excellence={d.excellence} />{/if}
					</div>
					<div class="maker small">
						<strong><LegalName first={d.user.first_name} last={d.user.last_name} /></strong>
						<span class="muted">{#if d.user.slack_id}<a href={slackProfile(d.user.slack_id)} target="_blank" rel="noreferrer" title="Their Slack profile">{d.user.slack_id}</a>{:else}no Slack{/if} · {d.user.verification_status}{d.user.ysws_eligible ? ', YSWS-eligible' : ', not YSWS-eligible'}</span>
						{#if d.telescreen_url}
							<a href={d.telescreen_url} target="_blank" rel="noreferrer" title="Their page on Telescreen" data-track="telescreen">Telescreen</a>
						{/if}
						{#if d.telescreen_hackatime_url}
							<a href={d.telescreen_hackatime_url} target="_blank" rel="noreferrer" title="This ship's Hackatime projects in Telescreen" data-track="telescreen-hackatime">Hackatime in Telescreen</a>
						{/if}
						{#if d.user.in_emporium}
							<span class="badge warn tiny" title={d.user.emporium_note ?? ''}>In the Emporium</span>
						{:else if isAdmin()}
							<button class="link-btn" disabled={emporiumBusy} data-track="emporium" onclick={letIntoEmporium} title="Reward a cool project: they can shop in the Smugglers' Emporium">Let into the Emporium</button>
						{/if}
					</div>
					{#if d.user.reviewer_note}<p class="note small" title={d.user.reviewer_note}>{d.user.reviewer_note}</p>{/if}
				</div>
				<div class="flags" data-track-view="checks-summary">
					<div class="flags-head">
						<h2>Checks</h2>
						{#if waiting}
							<span class="small" role="status">Running the checks…</span>
						{:else if evidenceError}
							<span class="small">Couldn't run them</span>
						{:else}
							<span class="small" class:ok={failing.length === 0 && checked}>{failing.length ? `${failing.length} to look at · ${passing.length} passed` : `All ${passing.length} passed`}{checked ? '' : ' · from earlier, running again…'}</span>
						{/if}
					</div>
					{#if evidenceError}
						<p class="callout warn small" role="alert">
							The checks couldn't be run: {evidenceError}
							<button class="link-btn" onclick={gather} disabled={gathering}>{gathering ? 'Trying…' : 'Try again'}</button>
						</p>
					{/if}
					{#if failing.length}
						<ul class="checks">
							{#each failing as c (c.id)}
								{@const state = c.status === 'inconclusive' ? 'unknown' : c.severity === 'info' || c.severity === 'warn' ? 'warn' : 'fail'}
								<li class={state} title={checkSummary(c)}>
									{@render icon(state)}
									<div>
										<strong>{c.status === 'inconclusive' ? "Couldn't check: " : ''}{c.name}</strong>
										{#if c.fraud}<span class="tag">fraud signal</span>{/if}
										{#if c.summary}<p>{checkSummary(c)}</p>{/if}
									</div>
								</li>
							{/each}
						</ul>
					{:else}
						<p class="small muted">{waiting ? 'Asking Hackatime, GitHub, the links and the Unified YSWS DB. The ship itself is ready to look at.' : evidenceError ? '' : 'Nothing flagged. The full list is below.'}</p>
					{/if}
				</div>
			</section>

			<!-- The details, in tabs. Only this part scrolls. -->
			<div class="evidence">
				<div class="tab-bar" role="tablist" aria-label="Details">
					{#each TABS as [key, label] (key)}
						<button role="tab" id="tab-{key}" data-track-tab={key} aria-selected={tab === key} aria-controls="panel-{key}" tabindex={tab === key ? 0 : -1}
							onclick={() => (tab = key)} onkeydown={tabKeys}>
							{label}
							{#if key === 'journal'}<span class="count">{journalMdShip ? 'JOURNAL.md' : `${d.journal?.length ?? 0} ${d.journal?.length === 1 ? 'entry' : 'entries'}`}</span>
							{:else if waiting && key !== 'prereview'}<span class="count">…</span>
							{:else if key === 'checks'}<span class="count" class:bad={failing.length}>{failing.length ? `${failing.length} to look at` : 'all passed'}</span>
							{:else if key === 'prereview'}<span class="count" class:bad={d.prereview?.ai_usage?.level === 'medium' || d.prereview?.ai_usage?.level === 'high'}>{d.prereview ? (AI_COUNTS[d.prereview.ai_usage?.level] ?? 'ready') : 'none yet'}</span>
							{:else if key === 'github'}<span class="count">{d.github ? `${d.github.commits.length}${d.github.truncated ? '+' : ''} commits` : 'no data'}</span>
							{:else if key === 'hardware'}<span class="count" class:bad={d.checks?.some((c) => c.id.startsWith('hw_') && c.status === 'fail' && c.severity === 'warn')}>{d.hardware ? `${d.hardware.files.counts.pcb ?? 0} PCB · ${(d.hardware.files.counts.cad ?? 0) + (d.hardware.files.counts.step ?? 0)} CAD` : 'no data'}</span>
							{:else if key === 'lapse'}<span class="count" class:bad={d.checks?.some((c) => c.id.startsWith('lapse_') && c.status === 'fail')}>{d.lapse?.timelapses?.length ? hours(d.lapse.seconds) : 'none'}</span>
							{:else}<span class="count">{d.hackatime ? hours(d.hackatime.seconds) : 'no data'}</span>{/if}
						</button>
					{/each}
				</div>

				{#if tab === 'checks'}
					<div class="tab-panel" role="tabpanel" id="panel-checks" data-track-view="tab.checks" aria-labelledby="tab-checks">
						<section class="part two">
							<div class="stack">
								<!-- What didn't pass is at the top, in full; here is the rest, names only. -->
								<div class="stack-sm">
									<h2>Passed <span class="muted h-count">{waiting ? '…' : `${passing.length} of ${d.checks.length}`}</span></h2>
									{#if passing.length}
										<ul class="passed">
											{#each passing as c (c.id)}
												<li title={c.summary || c.name}>{@render icon('pass')}<span>{c.name}</span></li>
											{/each}
										</ul>
									{:else}
										<p class="small muted">{waiting ? 'Still running.' : 'None yet.'}</p>
									{/if}
								</div>
								<div class="stack-sm">
									<h2><LegalName first={d.user.first_name} last={d.user.last_name} /></h2>
									<p class="small muted">{d.user.email}</p>
									{#if noteDraft === null}
										{#if d.user.reviewer_note}<p class="pre small note full">{d.user.reviewer_note}</p>{/if}
										<button class="link-btn small" onclick={() => (noteDraft = d.user.reviewer_note ?? '')}>{d.user.reviewer_note ? 'Edit the note on them' : 'Add a note on them'}</button>
									{:else}
										<label class="field">
											<span>Note on {makerName || 'them'}</span>
											<textarea bind:value={noteDraft} data-track="reviewer-note" style="min-height: 80px"></textarea>
											<small>Reviewers only. Shown on all their ships.</small>
										</label>
										<div class="row">
											<button class="btn small primary" onclick={saveNote}>Save</button>
											<button class="btn small ghost" onclick={() => (noteDraft = null)}>Cancel</button>
										</div>
										{#if noteError}<p class="callout warn small">{noteError}</p>{/if}
									{/if}
									{#if waiting}
										<p class="small muted" role="status">Searching the Unified YSWS DB for their other projects…</p>
									{:else}
										<UnifiedHistory person={d.unified_person} error={d.unified_person_error} />
									{/if}
									{#if p.submissions.length > 1}
										<h2 style="margin-top: 12px">Ships</h2>
										<ul class="ships small">
											{#each p.submissions as s (s.id)}
												<li>
													{#if s.id === sub.id}<strong>This ship</strong>{:else}<a href="/review/{s.id}">#{s.id}</a>{/if}
													<span class="muted">{STATUS_LABELS[s.status] ?? s.status} · {s.journal_md ? '–' : `${hours(s.new_seconds)} claimed`}{s.approved_seconds != null ? `, ${hours(s.approved_seconds)} approved` : ''} · {date(s.submitted_at)}</span>
												</li>
											{/each}
										</ul>
									{/if}
								</div>
							</div>
							<div class="stack-sm">
								<h2>Timeline</h2>
								<ol class="timeline">
									{#each d.events as ev (ev.id)}
										{@const hidden = ev.kind === 'internal_comment' || ev.kind === 'flagged' || (!ev.message && ev.internal)}
										{@const adminNote = ev.kind === 'internal_comment' && ev.by_admin}
										<li class:internal={hidden && !adminNote} class:admin-note={adminNote} class:other={ev.submission_id !== sub.id}>
											<div class="row between small">
												<span>
													{#if adminNote}<span class="admin-tag">Admin note</span>{/if}
													{#if ev.kind === 'flagged'}<strong>{EVENT_LABELS.flagged}</strong>{:else}<strong>{#if ev.kind !== 'note' && ev.actor?.id === d.user.id}<LegalName first={d.user.first_name} last={d.user.last_name} />{:else}{ev.kind === 'note' ? 'Crossroads' : (ev.actor?.name ?? 'Someone')}{/if}</strong> {eventLabel(ev)}{/if}
													{#if ev.seconds != null}{ev.kind === 'time_updated' ? ' ' : ' · '}{hours(ev.seconds)}{/if}
													<span class="muted"> · ship #{ev.submission_id}</span>
												</span>
												<span class="muted">{date(ev.created_at)}{ev.edited_at ? ' (edited)' : ''}</span>
											</div>
											{#if ev.message}<p><span class="badge info tiny">They see this</span> {ev.message}</p>{/if}
											{#if ev.deflation_reason}<p class="pre"><span class="badge tiny">Deflated because</span> {ev.deflation_reason}</p>{/if}
											{#if ev.internal}<p class="pre"><span class="badge tiny">Reviewers only</span> {ev.internal}</p>{/if}
										</li>
									{:else}
										<li class="muted small">Nothing yet.</li>
									{/each}
								</ol>
								<form class="stack-sm" onsubmit={postComment}>
									<label class="field">
										<span>Comment</span>
										<textarea bind:value={comment.message} data-track="comment" style="min-height: 64px" placeholder={comment.internal ? 'A note for other reviewers' : 'A message for them, shown on their project page'}></textarea>
									</label>
									<div class="row between">
										<label class="check small"><input type="checkbox" bind:checked={comment.internal} data-track="comment-internal" /> Only reviewers can see this</label>
										<button class="btn small" disabled={!comment.message.trim()}>{comment.internal ? 'Add note' : 'Send to them'}</button>
									</div>
									{#if commentError}<p class="callout warn small">{commentError}</p>{/if}
								</form>
							</div>
						</section>
						<section class="part unified" aria-label="What goes to the Unified YSWS DB" data-track-view="unified">
							<div class="row between">
								<h2>What goes to the Unified YSWS DB</h2>
								{#if d.unified_preview}
									<span class="small" class:ok={d.unified_preview.signed_off && !d.unified_preview.missing.length}>
										{!d.unified_preview.signed_off ? 'Sent once HQ signs it off' : d.unified_preview.missing.length ? 'Held back until it’s complete' : 'Ready: the sync sends it with Submit to Unified YSWS ticked'}
									</span>
								{/if}
							</div>
							{#if d.unified_preview}
								{@const u = d.unified_preview}
								{#if u.missing.length}
									<p class="callout warn small">"Submit to Unified YSWS" waits for: {u.missing.join(', ')}.</p>
								{/if}
								<div class="unified-grid">
									<div class="stack-sm">
										<span class="small muted">Optional - Override Hours Spent</span>
										<strong class="hours-sent">{u.hours}h</strong>
										<span class="small muted">Optional - Override Hours Spent Justification{u.signed_off ? '' : ' (so far; HQ’s sign-off adds a line)'}</span>
										<pre class="justification">{u.justification}</pre>
									</div>
									<dl class="sent-fields small">
										{#each u.fields as f (f.name)}
											<dt>{f.name}</dt>
											<dd class:missing={f.missing}>{f.missing ? 'Missing' : f.value}</dd>
										{/each}
									</dl>
								</div>
							{:else}
								<p class="small muted">Nothing yet: the row is written once a reviewer approves the ship. Its justification carries where the time came from (Hackatime or the journal), the technical features, the reviewer's justification, every deflation and why, the fraud check if there was one, and HQ's sign-off.</p>
							{/if}
						</section>
					</div>
				{:else if tab === 'prereview' && d.prereviews_visible}
					<div class="tab-panel part" role="tabpanel" id="panel-prereview" data-track-view="tab.prereview" aria-labelledby="tab-prereview">
						{#if d.prereview && new Date(d.prereview.created_at) < new Date(sub.counted_at)}
							<p class="callout info small">Made before the maker added the time they tracked since shipping ({date(sub.counted_at)}), so it doesn't cover their latest work.</p>
						{/if}
						<PrereviewPanel prereview={d.prereview} />
					</div>
				{:else if tab === 'github'}
					<div class="tab-panel part" role="tabpanel" id="panel-github" data-track-view="tab.github" aria-labelledby="tab-github">
						{#if waiting}
							<p class="muted" role="status">Asking GitHub about the repo and its commits…</p>
						{:else}
							<GitHubPanel github={d.github} githubError={d.github_error} repoUrl={p.repo_url} days={d.days} windowStart={d.window_start} {reship}
								commitSeconds={d.commit_seconds} afterLastCommit={d.after_last_commit_seconds} commitTimeError={d.commit_time_error} />
						{/if}
					</div>
				{:else if tab === 'hardware'}
					<div class="tab-panel part" role="tabpanel" id="panel-hardware" data-track-view="tab.hardware" aria-labelledby="tab-hardware">
						{#if waiting}
							<p class="muted" role="status">Asking GitHub for the repo's files…</p>
						{:else}
							<HardwarePanel hardware={d.hardware} submissionId={sub.id} checks={d.checks} repoUrl={p.repo_url} demoUrl={p.demo_url} />
						{/if}
					</div>
				{:else if tab === 'lapse'}
					<div class="tab-panel part" role="tabpanel" id="panel-lapse" data-track-view="tab.lapse" aria-labelledby="tab-lapse">
						{#if waiting}
							<p class="muted" role="status">Asking Lapse for their timelapses…</p>
						{:else}
							<!-- A JOURNAL.md ship claims no time to cut from: its reviewer counts the hours. -->
							<LapsePanel lapse={d.lapse} submission={sub} checks={d.checks} hardware={p.hardware} cuts={stage && d.can_decide && !journalMdShip ? lapseCuts : null} oncuts={setLapseCuts} cutBefore={lapseCutBefore} />
						{/if}
					</div>
				{:else if tab === 'journal'}
					<div class="tab-panel part" role="tabpanel" id="panel-journal" data-track-view="tab.journal" aria-labelledby="tab-journal">
						{#if sub.journal_md}
							<!-- A JOURNAL.md mode ship claims no time: the reviewer reads its JOURNAL.md at its commit and sets the hours. -->
							<JournalMdPanel journalMd={d.journal_md} earlier={p.submissions.filter((s) => s.id < sub.id && s.status === 'approved')} />
						{:else}
							<p class="small muted">The journal entries this ship claims, oldest first. Check that the decisions make sense, the work is theirs, and the time shows up in the project.</p>
							{#each d.journal ?? [] as entry (entry.id)}
								<JournalEntry {entry} compact />
							{:else}
								{#if !entriesGone}<p class="muted">No entries.</p>{/if}
							{/each}
							{#if entriesGone}<p class="callout info small">Entries are missing here: since this ship was rejected, its maker has changed, deleted or shipped them again. Its later ships show them as they are now.</p>{/if}
						{/if}
					</div>
				{:else}
					<div class="tab-panel part" role="tabpanel" id="panel-hackatime" data-track-view="tab.hackatime" aria-labelledby="tab-hackatime">
						{#if waiting}
							<p class="muted" role="status">Asking Hackatime for their time…</p>
						{:else}
							<HackatimePanel hackatime={d.hackatime} hackatimeError={d.hackatime_error} submission={sub} earlierSeconds={p.approved_seconds}
								days={d.days} windowStart={d.window_start} {reship} checks={d.checks} telescreenUrl={d.telescreen_hackatime_url} />
						{/if}
					</div>
				{/if}
			</div>

			<!-- The hours and the decision, sized to the window. -->
			<aside class="rail" id="decide" aria-label="Decision">
				<dl class="numbers">
					<div class="lead"><dt>Claimed</dt><dd>{journalMdShip ? '–' : hours(sub.new_seconds)}</dd></div>
					{#if sub.approved_seconds != null}<div><dt>Approved so far</dt><dd>{hours(sub.approved_seconds)}</dd></div>{/if}
					{#if journalShip}
						<div><dt>From</dt><dd>{journalMdShip ? 'Its JOURNAL.md' : entriesGone ? 'Its journal' : `${d.journal?.length ?? 0} journal ${d.journal?.length === 1 ? 'entry' : 'entries'}`}</dd></div>
					{:else}
						<div><dt>Hackatime now</dt><dd>{waiting ? '…' : d.hackatime ? hours(d.hackatime.seconds) : '–'}</dd></div>
					{/if}
					<div><dt>Earlier ships</dt><dd>{hours(p.approved_seconds)}</dd></div>
				</dl>
				{#if p.moved_by_reviewer_at && shipSource !== projectSource}
					<!-- A reviewer moved the project while this ship waited: it keeps the time it claimed. -->
					<!-- Once it's decided, only what it was reviewed on. -->
					{@const on = timeSource(sub)}
					{@const later = { journal_md: 'only its later ships are reviewed on its JOURNAL.md', crossroads: 'only its later ships count journal time', hackatime: 'only its later ships count Hackatime time' }[projectSource] ?? "its maker hasn't picked how later ships track time yet"}
					<p class="callout info small">Moved from {journalShip ? 'hardware' : 'software'}{stage ? ' during review' : ''}{stage ? `. Judge it on ${on}${journalMdShip ? '' : ', as it claimed'}: ${later}.` : `; reviewed on ${on}.`}</p>
				{/if}
				{#if paidOtherWay}
					<p class="callout warn small">This project was already paid for {journalShip ? 'Hackatime' : 'journal'} time. Check it isn't the same work.</p>
				{/if}
				<!-- Under the numbers, as wide as them all. -->
				{#if !journalShip}
					<dl class="ai-time" class:over={!waiting && aiShare > AI_LIMIT}>
						<dt>AI coding{!waiting && aiShare > AI_LIMIT ? `, over ${AI_LIMIT}%` : ''}</dt>
						<dd>{waiting ? '…' : d.hackatime?.ai_seconds != null ? `${hours(d.hackatime.ai_seconds)} · ${aiShare ?? 0}%` : '–'}</dd>
					</dl>
				{/if}

				{#if result}
					<div class="callout good small" role="status">
						<strong>Saved. It's now: {STATUS_LABELS[d.submission.status] ?? d.submission.status}.</strong>
						{#if result.stamps_paid || result.boxes_granted.length}
							<span>Paid {result.stamps_paid} tickets{result.boxes_granted.length ? ` and gave ${result.boxes_granted.length} box(es)` : ''}.</span>
						{/if}
						{#if result.stamps_forfeited}<span>Took back the {result.stamps_forfeited} tickets the project earned.</span>{/if}
						<!-- The bar's links too, since on a phone it's scrolled away by now. -->
						<div class="row">
							<button class="btn small primary" onclick={nextReview} disabled={moving}>{moving ? 'Finding one…' : 'Next review'}</button>
							<a class="btn small ghost" href="/review?stage={queueStage}">Back to the queue</a>
						</div>
						{#if nextMsg}<span>{nextMsg}</span>{/if}
					</div>
				{/if}
				{#if stage && d.can_decide}
					<form class="decision" onsubmit={decide} data-track-view="decision">
						<h2>{STAGES[queueStage].label}</h2>
						<div class="form-cols">
							<div class="form-a">
								{#if stage === 'review' && returnedBy}
									<div class="callout info small returned" role="note">
										<strong>{returnedBy.actor?.name ?? 'Someone'} sent this back from {FROM[returnedBy.stage] ?? 'a later stage'}{sub.returned_to === session.me.id ? ' for you to change' : ` for ${returnedApproval?.actor?.name ?? 'its reviewer'} to change`}:</strong>
										<p class="pre">{returnedBy.internal}</p>
										{#if returnedApproval}<span class="muted">The review it had is filled in below{returnedApproval.seconds != null ? `: ${hours(returnedApproval.seconds)}` : ''}.</span>{/if}
									</div>
								{/if}
								{#if stage !== 'review'}
									<div class="chain small">
										{#if approval}<p>{approval.actor?.name ?? 'A reviewer'} approved <strong>{hours(approval.seconds)}</strong>{journalMdShip ? '' : ` of ${hours(sub.new_seconds)}`} · {date(approval.created_at)}</p>{/if}
										{#if editing}
											<div class="edit-review">
												<label class="field grow">
													<span>Technical features</span>
													<textarea bind:value={editFeatures} data-track="edit.technical-features" required></textarea>
												</label>
												<label class="field grow">
													<span>Justification</span>
													<textarea bind:value={editJustification} data-track="edit.justification"></textarea>
													<small>Both go to the Unified YSWS DB. The old text stays on the timeline.</small>
												</label>
												<button type="button" class="btn small ghost" onclick={() => (editing = false)}>Keep the review as it was</button>
											</div>
										{:else}
											{#if sub.technical_features}<p><span class="muted">Technical features:</span> {sub.technical_features}</p>{/if}
											{#if sub.internal_notes}<p class="pre"><span class="muted">Justification:</span> {sub.internal_notes}</p>{/if}
										{/if}
										{#if sub.feedback}<p class="pre"><span class="muted">Feedback for them:</span> {sub.feedback}</p>{/if}
										{#if approval?.deflation_reason}<p><span class="muted">Deflated because:</span> {approval.deflation_reason}</p>{/if}
										{#if sub.override_reason}
											{#if journalMdShip}
												<p class="override">Hours counted in the JOURNAL.md (<strong>{hours(sub.approved_seconds)}</strong>): {sub.override_reason}</p>
											{:else}
												<p class="override">Approved for <strong>more than {claimedBy}</strong> ({hours(sub.approved_seconds)} of {hours(sub.new_seconds)}): {sub.override_reason}</p>
											{/if}
										{/if}
										{#if sub.fraud_reasons?.length}
											<p>Sent to the fraud check for: {#each sub.fraud_reasons as r, i}{i ? ', ' : ''}<span class="badge warn">{reasonLabel(r)}</span>{/each}</p>
										{/if}
										<!-- Robert, Hack Club's Fraud Squad (backend/api/robert.go) -->
										{#if stage === 'fraud' && d.robert}
											{#if d.robert.skipped}
												<p class="callout warn small">Not going to Robert: {d.robert.skipped}. It's up to a fraud reviewer here.</p>
											{:else if d.robert.state === 'awaiting_review'}
												<p class="callout info small">Waiting on Robert, Hack Club's Fraud Squad. You can still decide it yourself: the first decision wins.</p>
											{:else if d.robert.error}
												<p class="callout warn small">Couldn't reach Robert about it yet ({d.robert.error}). Crossroads keeps trying.</p>
											{:else if !d.robert.state}
												<p class="callout info small">Going to Robert, Hack Club's Fraud Squad, within a minute.</p>
											{/if}
										{/if}
										{#if fraudPass}
											<p>{fraudPass.actor?.name} {fraudPass.seconds < approval?.seconds ? `cut it to ${hours(fraudPass.seconds)}` : 'passed it'} in the fraud check{fraudPass.deflation_reason ? `: ${fraudPass.deflation_reason}` : ''}</p>
											{#if fraudPass.internal}<p class="pre"><span class="muted">Fraud check addition:</span> {fraudPass.internal}</p>{/if}
										{:else if stage === 'hq'}
											<p class="muted">No fraud check: nothing was flagged.</p>
										{/if}
									</div>
									{#if stage === 'hq' && !editing && action === 'approve'}
										<button type="button" class="btn small ghost edit-btn" data-track="edit-review" onclick={startEditing}>Edit the review</button>
									{/if}
								{/if}
								<div class="row actions">
									<label class="check"><input type="radio" bind:group={action} value="approve" data-track="choice.approve" /> {approveWord}</label>
									<label class="check" title="They can change the project and ship it again."><input type="radio" bind:group={action} value="reject" data-track="choice.soft-reject" /> Soft reject</label>
									{#if canHardReject(session.me)}<label class="check" title={canManageRejections(session.me) ? "For fraud: the project can't be shipped again unless HQ or an admin allows it." : "For fraud: HQ or an admin checks it first. Once they agree, the project can't be shipped again; its owner isn't told until then."}><input type="radio" bind:group={action} value="hard_reject" data-track="choice.hard-reject" /> Hard reject</label>{/if}
									{#if stage !== 'review'}<label class="check" title="Back to {approvedBy}, who approved it, with a note saying what to change."><input type="radio" bind:group={action} value="send_back" data-track="choice.send-back" /> Send back to {approvedBy}</label>
										<label class="check" title="Back in the review queue for anyone to pick up and review afresh, with a note on its timeline."><input type="radio" bind:group={action} value="send_back_queue" data-track="choice.send-back-queue" /> Send back to the review queue</label>{/if}
									{#if stage === 'hq'}<label class="check" title="Back to the fraud check, keeping the review, with a note saying what to look at. It comes back here once it passes."><input type="radio" bind:group={action} value="fraud_check" data-track="choice.send-to-fraud" /> Send to the fraud check</label>{/if}
								</div>
								{#if action === 'reject'}
									<p class="small muted">They can change the project and ship it again.</p>
								{:else if action === 'hard_reject'}
									<p class="small muted">For fraud. The project can't be shipped again unless HQ or an admin allows it.</p>
								{:else if action === 'send_back'}
									<p class="small muted">It goes back to {approvedBy}'s "Changes requested" list with your note, and their review filled in to change. Anyone can still pick it up if they're away.</p>
								{:else if action === 'send_back_queue'}
									<p class="small muted">It goes back in the review queue as a new ship, for anyone to review from scratch. {approvedBy}'s review is cleared; your note stays on its timeline.</p>
								{:else if action === 'fraud_check'}
									<p class="small muted">It keeps {approvedBy}'s review and hours. The fraud check passes, cuts or rejects it as usual, then it comes back here for sign-off. Its owner isn't told.</p>
								{/if}
								{#if action === 'approve'}
									<label class="field">
										<span>Hours</span>
										<input type="number" min="0" step="0.01" max={overriding ? undefined : toHours(maxSeconds)} bind:value={approvedHours} data-track="hours" />
										<small>{journalMdShip && overriding ? 'Count the hours in its JOURNAL.md for the new work.' : overriding ? `${journalShip ? 'Its journal claims' : 'Hackatime tracked'} ${hours(sub.new_seconds)}; more needs a reason.` : `Up to ${hours(maxSeconds)}.`} {deflatedBy > 0 ? `Deflated by ${cutText(deflatedBy)}: cut time can't be shipped again.` : "Cut time can't be shipped again."}</small>
									</label>
									{#if deflatedBy > 0}
										<label class="field grow">
											<span>Why deflated?</span>
											<textarea bind:value={deflationReason} data-track="deflation-reason" required={!lapseCutText} placeholder={lapseCutText ? 'Anything to add to the Lapse cuts below.' : 'For example: about 2 hours were a tutorial followed line by line.'}></textarea>
											{#if lapseCutText}<small class="pre">{lapseCutText}</small>{/if}
											<small>{lapseCutText ? 'Your Lapse cuts go in with it, as above.' : 'Required.'} Reviewers only; goes to the Unified YSWS DB.</small>
										</label>
									{/if}
									{#if canOverride}
										{#if needsReason}
											<label class="field grow">
												<span>{journalMdShip ? 'How did you count the hours?' : `Why more than ${journalShip ? 'the journal' : 'Hackatime'}?`}</span>
												<textarea bind:value={overrideReason} data-track="override-reason" required placeholder={journalMdShip
													? 'For example: 5 entries since the last ship, 12 hours in all; the soldering entry looks generous, so I counted 2 of its 3 hours. For 0h, why nothing counts.'
													: journalShip
													? 'For example: 3 hours testing the board that they did but never wrote an entry for.'
													: "For example: 3 hours soldering and testing the board, which Hackatime can't track."}></textarea>
												<small>{journalMdShip ? 'Required.' : 'Required to go over.'} Goes to HQ and the Unified YSWS DB.</small>
											</label>
										{/if}
									{/if}
									{#if stage === 'review'}
										<label class="check small"><input type="checkbox" bind:checked={sendToFraud} data-track="send-to-fraud" /> Send it to the fraud check</label>
									{/if}
								{/if}
							</div>
							<div class="form-b">
								{#if action === 'approve' && stage === 'review'}
									<label class="field grow">
										<span>Technical features</span>
										<textarea bind:value={technicalFeatures} data-track="technical-features" required placeholder="For example: a level editor, online leaderboards, and its own physics engine."></textarea>
										<small>Required. What accounts for the hours. Goes to the Unified YSWS DB.</small>
									</label>
								{/if}
								{#if showNotes}
									<label class="field grow">
										<span>{action === 'send_back' ? `What should ${approvedBy} change?` : action === 'send_back_queue' ? 'Why send it back?' : action === 'fraud_check' ? 'What should the fraud check look at?' : action === 'hard_reject' ? 'Why, for HQ and the admins' : stage === 'review' ? 'Additional justification' : stage === 'fraud' && action === 'approve' ? 'Review addition' : 'Notes'}</span>
										<textarea bind:value={notes} data-track="notes" required={sendingOn || action === 'hard_reject'} placeholder={action === 'fraud_check' ? 'For example: most of the commits landed in one hour, and the repo was created last week.' : stage === 'review' && action === 'approve' ? 'What you checked: you ran it, the commits match the time, the demo works.' : stage === 'fraud' && action === 'approve' ? 'For example: the commits line up with the Hackatime heartbeats, and the repo is theirs.' : action === 'send_back' ? 'For example: the technical features don\'t say what took 12 hours.' : ''}></textarea>
										<small>
											{action === 'send_back' ? 'Required. They see it at the top of the review.' : action === 'send_back_queue' ? 'Required. Reviewers only; the next reviewer sees it on the timeline.' : action === 'fraud_check' ? 'Required. Reviewers only; the fraud check sees it on the timeline.' : action === 'hard_reject' ? 'Required.' : stage === 'review' && action === 'approve' ? 'Reviewers only. Goes to the Unified YSWS DB.' : stage === 'fraud' && action === 'approve' ? 'Reviewers only. HQ sees it, and it goes to the Unified YSWS DB.' : 'Reviewers only.'}
										</small>
									</label>
								{/if}
								{#if givesFeedback}
									<label class="field grow">
										<span>Feedback for {approvedBy}</span>
										<textarea bind:value={reviewerFeedback} data-track="reviewer-feedback" maxlength="5000" placeholder="For example: good catch on the copied tutorial. Next time, say which hours it covers."></textarea>
										<small>Optional. Other reviewers can see it; the maker can't.</small>
									</label>
								{/if}
								{#if !sendingOn}
									<label class="field grow">
										<span>{givesFeedback ? 'Feedback for the maker' : 'Feedback for them'}</span>
										{#if templates.length}
											<select onchange={useTemplate} aria-label="Insert a feedback template">
												<option value="">Insert a template…</option>
												{#each templates as t}<option value={t.id}>{t.title}</option>{/each}
											</select>
										{/if}
										<textarea bind:value={feedback} data-track="feedback" required={action === 'reject' || action === 'hard_reject'}></textarea>
										<small>{action === 'reject' || action === 'hard_reject' ? 'Required. ' : 'Optional. '}They see this on their project page.{stage === 'hq' && action === 'approve' && sub.feedback ? " It replaces the reviewer's feedback." : ''}</small>
									</label>
								{/if}
								{#if formError}<p class="callout warn small">{formError}</p>{/if}
								{#if action === 'approve'}
									<p class="small muted next">
										{checked ? whatNext : evidenceError ? "The checks couldn't be run, so this can't be approved yet. Try them again above." : 'The checks are still running. You can approve once they are in.'}
									</p>
								{/if}
								<!-- Rejecting or sending back needs no checks; approving waits for this visit's. -->
								<button class="btn primary submit" disabled={busy || (action === 'approve' && !checked)}>
									{busy ? 'Saving…' : action === 'approve' ? approveWord : action === 'reject' ? 'Soft reject' : action === 'hard_reject' ? 'Hard reject' : action === 'fraud_check' ? 'Send to the fraud check' : action === 'send_back_queue' ? 'Send back to the queue' : `Send back to ${approvedBy}`}
								</button>
							</div>
						</div>
					</form>
				{:else if stage}
					<h2>{STAGES[queueStage].label}</h2>
					<p class="callout info small">{d.cant_decide_reason}</p>
				{:else if sub.status === 'reject_check'}
					<h2>Hard reject check</h2>
					<p class="callout warn small">Hard-rejected, waiting for HQ or an admin to check it. Nothing has happened to the project yet, and its owner hasn't been told.</p>
					{#if canManageRejections(session.me) && d.user.id !== session.me.id}
						<HardRejectActions submissionId={sub.id} projectName={d.project.name} ownerName={makerName || undefined} held onchange={load} />
					{/if}
				{:else if !result}
					<p class="callout info small">This ship has been decided: {STATUS_LABELS[sub.status] ?? sub.status}{sub.approved_seconds != null ? `, ${hours(sub.approved_seconds)}` : ''}.</p>
				{/if}
				{#if sub.status === 'rejected'}
					<RejectionControls submissionId={sub.id} projectId={d.project.id} block={d.resubmit_block} mine={d.user.id === session.me.id} onchange={load} />
				{/if}
			</aside>
		</div>
	</div>
{:else}
	<p class="loading muted" role="status">Loading…</p>
{/if}

<style>
	/* The review page fills the window like an app (after Ari): a slim bar,
	   then the summary across the top, the details under it (the only part
	   that scrolls), and the decision in a rail sized to the window. On small
	   or short screens it falls back to one scrolling page. */
	.review-page {
		/* Tokens of its own, so the three themes below can swap them. */
		--rv-page: transparent;
		--rv-surface: var(--row-bg);
		--rv-rail: rgb(0 0 0 / 0.3);
		--rv-line: rgb(255 255 255 / 0.13);
		--rv-sunk: rgb(0 0 0 / 0.28);
		--rv-bar: rgb(0 0 0 / 0.55);
		--rv-tabs: rgb(30 28 28 / 0.92);
		--rv-on-danger: #000;
		--rv-alarm: #dc2626; /* bright red, in every theme */
		font-family: 'Crimson Pro', Georgia, serif;
		font-size: 19px;
		color: var(--text);
		background: var(--rv-page);
		min-height: 100dvh;
		display: flex;
		flex-direction: column;
	}
	/* Dark and light are calmer than the photo: a soft slate and a warm paper,
	   neither pure black nor white. */
	.review-page[data-theme='dark'] {
		color-scheme: dark;
		--bg: #1f2227; --rv-page: #1f2227; --rv-surface: #262a30; --rv-rail: #22262b; --rv-bar: #1b1e22; --rv-tabs: #262a30;
		--rv-line: #363c44; --rv-sunk: #1d2025; --row-bg: #262a30;
		--text: #e4e2dc; --muted: #a8acb2; --faint: #9095a0; --ink: #16181b;
		--body: #3a4049; --head: #5d6776; --deep: #353b43; --deepest: #191b1f; --light: #4a515b;
		--navy: #2f3540; --navy-deep: #1b1e23;
		--good: #93c77f; --good-bg: #26312a; --warn: #e2a56e; --warn-bg: #3a2f26;
		--info: #8fb3e3; --info-bg: #243142; --danger: #e8836f; --rv-on-danger: #16181b;
	}
	.review-page[data-theme='light'] {
		color-scheme: light;
		--bg: #e8e4dc; --rv-page: #e8e4dc; --rv-surface: #f3f0ea; --rv-rail: #ece8e0; --rv-bar: #ddd8ce; --rv-tabs: #f3f0ea;
		--rv-line: #d3cdc2; --rv-sunk: #e6e1d8; --row-bg: #f3f0ea;
		--text: #2b2c2f; --muted: #5d6067; --faint: #6c6f76; --ink: #2b2c2f;
		--body: #dbd5ca; --head: #c3baa9; --deep: #ddd7cc; --deepest: #e4dfd6; --light: #cfc8bb;
		--navy: #e0dad0; --navy-deep: #fbf9f5;
		--good: #3f7a2c; --good-bg: #e0ead6; --warn: #a3541d; --warn-bg: #f2e3d5;
		--info: #2f5f9c; --info-bg: #dce5f0; --danger: #b13b27; --rv-on-danger: #fff;
	}
	.review-page[data-theme='light'] :global(.callout),
	.review-page[data-theme='dark'] :global(.callout) { border-color: var(--rv-line); }
	.review-page[data-theme='light'] :global(.btn.ghost),
	.review-page[data-theme='dark'] :global(.btn.ghost) { background: transparent; }
	.review-page :global(.small) { font-size: 17px; }
	.review-page :global(h2) { font-size: 24px; }
	.review-page :global(.btn.small) { font-size: 18px; padding: 2px 12px; }
	.review-page :global(.badge) { font-size: 16px; padding: 1px 10px; }
	.review-page :global(.field > span) { font-size: 18px; padding: 3px 12px; border-radius: 10px 10px 0 0; }
	.review-page :global(.field input), .review-page :global(.field textarea), .review-page :global(.field select) { font-size: 18px; padding: 6px 12px; border-radius: 0 0 10px 10px; }
	/* The template picker sits flush on the text box under it. */
	.review-page :global(.field span + select) { border-radius: 0; margin: 0; box-shadow: inset 0 -1px 0 var(--rv-line); }
	.review-page :global(.field select + textarea) { border-radius: 0 0 10px 10px; margin-top: 0; }
	.review-page :global(.field small) { font-size: 15px; padding-top: 3px; }
	.review-page :global(.callout) { margin: 0; padding: 10px 14px; }
	.loading { padding: 24px; }

	.rv-bar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 6px 14px;
		padding: 8px 16px;
		background: var(--rv-bar);
		border-bottom: 1px solid var(--rv-line);
		font-size: 17px;
	}
	.back { display: inline-flex; align-items: center; gap: 2px; padding: 2px 12px 2px 6px; border-radius: 999px; box-shadow: inset 0 0 0 1px var(--head); color: var(--text); text-decoration: none; }
	.back:hover { background: var(--deep); }
	.back svg, .rv-bar .btn svg, .state { width: 16px; height: 16px; flex: none; fill: none; stroke: currentColor; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
	.claim { margin-left: auto; display: inline-flex; align-items: center; gap: 8px; color: var(--muted); }
	.themes { display: inline-flex; padding: 2px; border-radius: 999px; background: var(--rv-sunk); }
	.themes button { padding: 1px 12px; border: 0; border-radius: 999px; background: transparent; color: var(--muted); font: inherit; font-size: 16px; cursor: pointer; }
	.themes button[aria-pressed='true'] { background: var(--body); color: var(--text); }
	.notice { margin: 0; padding: 6px 16px; background: var(--info-bg); border-bottom: 1px solid var(--rv-line); }

	.body {
		display: grid;
		grid-template-columns: minmax(0, 1fr);
		grid-template-areas: 'base' 'rail' 'evidence';
		background: var(--rv-surface);
		flex: 1;
	}
	.base { grid-area: base; }
	.evidence { grid-area: evidence; }
	.rail { grid-area: rail; }

	.base { display: grid; grid-template-columns: minmax(0, 1fr); gap: 14px 22px; padding: 16px 20px; border-bottom: 1px solid var(--rv-line); }
	@media (min-width: 760px) {
		.base { grid-template-columns: minmax(0, 200px) minmax(0, 1.15fr) minmax(0, 1fr); }
		.base:not(:has(.shot)) { grid-template-columns: minmax(0, 1.15fr) minmax(0, 1fr); }
	}
	/* Folded (the Lapse tab): one line, the rest hidden but kept as it is. */
	.fold-bar { grid-column: 1 / -1; display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; }
	.fold-name { font-size: 24px; line-height: 1.1; overflow-wrap: anywhere; }
	.fold-toggle { margin-left: auto; display: inline-flex; align-items: center; gap: 6px; }
	.fold-toggle svg { width: 16px; height: 16px; fill: none; stroke: currentColor; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
	.base.folded { padding-block: 10px; }
	.base.folded > :not(.fold-bar) { display: none; }
	.shot { display: block; align-self: start; border-radius: 10px; overflow: hidden; background: var(--deepest); }
	.shot img { display: block; width: 100%; max-height: 180px; object-fit: contain; }
	.summary { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
	.title-row { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 10px; }
	.title-row h1 { font-size: 34px; line-height: 1.05; overflow-wrap: anywhere; }
	.description {
		margin: 0; padding: 0; border: 0; background: none; color: inherit; font: inherit; text-align: left; cursor: default;
		display: -webkit-box; -webkit-line-clamp: 3; line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden;
	}
	.description.clipped { cursor: pointer; }
	.description.clipped:hover { text-decoration: underline; }
	.read-all { align-self: flex-start; }
	.desc-dialog {
		width: min(640px, calc(100vw - 32px));
		padding: 24px 28px;
		color: var(--text);
		background: var(--row-bg);
		border: 0;
		border-radius: var(--radius);
		box-shadow: 0 24px 60px rgb(0 0 0 / 0.6);
		font-family: 'Crimson Pro', Georgia, serif;
	}
	.desc-dialog::backdrop { background: rgb(0 0 0 / 0.7); }
	.desc-dialog h2 { font-size: 30px; margin: 0 0 12px; }
	.desc-full { margin: 0 0 16px; max-height: 65vh; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; }
	/* What the maker wrote when shipping. Long notes scroll, so the summary stays put. */
	.ship-notes { max-height: 7.5em; overflow: auto; padding: 4px 10px; border-radius: 8px; background: var(--rv-sunk); white-space: pre-wrap; overflow-wrap: anywhere; }
	.links { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
	.maker { display: flex; flex-wrap: wrap; align-items: baseline; gap: 2px 10px; }
	.note { margin: 0; padding: 4px 10px; border-radius: 8px; background: var(--rv-sunk); display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
	.note.full { display: block; white-space: pre-wrap; }
	.flags { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
	.flags-head { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; }

	.checks { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: 5px; }
	.checks li { display: flex; gap: 8px; align-items: flex-start; padding: 5px 10px; border-radius: 8px; font-size: 17px; line-height: 1.3; }
	.checks li .state { margin-top: 2px; }
	.checks li p { margin: 1px 0 0; color: var(--muted); font-size: 16px; }
	.passed { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 15em), 1fr)); gap: 2px 18px; }
	.passed li { display: flex; align-items: flex-start; gap: 8px; padding: 3px 0; font-size: 16px; line-height: 1.3; }
	.passed .state { color: var(--good); margin-top: 2px; }
	.h-count { font-size: 17px; margin-left: 6px; }
	.checks li.fail { background: var(--warn-bg); box-shadow: inset 0 0 0 1px var(--danger); }
	.checks li.fail .state { color: var(--danger); }
	.checks li.warn { background: var(--warn-bg); }
	.checks li.warn .state { color: var(--warn); }
	.checks li.unknown { background: var(--rv-sunk); box-shadow: inset 0 0 0 1px var(--head); }
	.checks li.pass .state { color: var(--good); }
	.tag { display: inline-block; margin-left: 6px; padding: 0 8px; border-radius: 999px; font-size: 13px; background: var(--danger); color: var(--rv-on-danger); vertical-align: 2px; }

	.evidence { display: flex; flex-direction: column; min-width: 0; }
	/* Scrolls sideways on a phone, so the last tab is never cut off. */
	/* Its own height (flex: none): as a scroll container in the evidence column it could shrink to nothing. */
	.tab-bar { display: flex; gap: 4px; padding: 8px 20px 0; border-bottom: 1px solid var(--rv-line); position: sticky; top: 0; z-index: 1; background: var(--rv-tabs); overflow-x: auto; scrollbar-width: thin; flex: none; }
	.tab-bar button { flex: none; white-space: nowrap; display: inline-flex; align-items: baseline; gap: 8px; padding: 6px 14px; border: 0; border-bottom: 2px solid transparent; background: transparent; color: var(--muted); font: inherit; font-size: 18px; cursor: pointer; }
	.tab-bar button:hover { color: var(--text); }
	.tab-bar button[aria-selected='true'] { color: var(--text); border-bottom-color: var(--text); }
	.count { font-size: 14px; padding: 0 8px; border-radius: 999px; background: var(--rv-sunk); color: var(--muted); }
	.count.bad { background: var(--warn-bg); color: var(--warn); }
	.tab-panel { display: flex; flex-direction: column; }
	.part { display: flex; flex-direction: column; gap: 12px; padding: 16px 20px; min-width: 0; }
	.part + .part { border-top: 1px solid var(--rv-line); }
	.two { display: grid; grid-template-columns: minmax(0, 1fr); gap: 20px 28px; }
	@media (min-width: 1200px) { .two { grid-template-columns: minmax(0, 1.3fr) minmax(0, 1fr); } }
	.unified-grid { display: grid; grid-template-columns: minmax(0, 1fr); gap: 16px 28px; }
	@media (min-width: 1200px) { .unified-grid { grid-template-columns: minmax(0, 1.6fr) minmax(0, 1fr); } }
	.hours-sent { font-size: 26px; font-weight: 400; font-variant-numeric: tabular-nums; }
	.justification { margin: 0; padding: 10px 14px; border-radius: 10px; background: var(--rv-sunk); font: inherit; font-size: 17px; line-height: 1.45; white-space: pre-wrap; overflow-wrap: anywhere; }
	.sent-fields { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: 3px 12px; margin: 0; align-content: start; }
	.sent-fields dt { color: var(--muted); }
	.sent-fields dd { margin: 0; overflow-wrap: anywhere; }
	.sent-fields dd.missing { color: var(--warn); }
	.ships { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: 2px; }

	.rail { display: flex; flex-direction: column; gap: 12px; padding: 14px 18px; background: var(--rv-rail); border-bottom: 1px solid var(--rv-line); min-width: 0; }
	.numbers { display: grid; grid-template-columns: repeat(auto-fit, minmax(110px, 1fr)); gap: 6px; margin: 0; }
	.numbers div { padding: 4px 10px; border-radius: 8px; background: var(--rv-sunk); }
	.numbers dt { color: var(--muted); font-size: 14px; }
	.numbers dd { margin: 0; font-size: 20px; font-variant-numeric: tabular-nums; }
	.numbers .lead dd { font-size: 24px; }
	/* One line, the numbers' gap below them. */
	/* Tucked under the numbers, unless something sits between them. */
	.ai-time { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; margin: 0; padding: 10px 10px; border-radius: 8px; background: var(--rv-sunk); }
	.ai-time dt { color: var(--muted); font-size: 17px; }
	.ai-time dd { margin: 0; font-size: 22px; font-variant-numeric: tabular-nums; }
	.numbers + .ai-time { margin-top: -6px; }
	.ai-time.over { background: var(--rv-alarm); }
	.ai-time.over dt, .ai-time.over dd { color: #fff; }

	.decision { display: flex; flex-direction: column; gap: 10px; flex: 1; min-height: 0; }
	.form-cols, .form-a, .form-b { display: flex; flex-direction: column; gap: 10px; min-width: 0; }
	.actions { gap: 4px 16px; }
	.submit { align-self: stretch; }
	.next { margin: 0; }
	.chain { display: flex; flex-direction: column; gap: 4px; padding: 8px 12px; border-radius: 10px; background: var(--rv-sunk); max-height: 150px; overflow-y: auto; scrollbar-width: thin; }
	.chain p { margin: 0; }
	/* HQ editing the review: room for the text boxes. */
	.chain:has(.edit-review) { max-height: none; }
	.edit-review { display: flex; flex-direction: column; gap: 8px; margin: 4px 0; }
	.edit-review .btn, .edit-btn { align-self: flex-start; }
	.returned { display: flex; flex-direction: column; gap: 4px; }
	.returned p { margin: 0; }
	.override { padding: 4px 8px; border: 1px solid var(--warn); background: var(--warn-bg); border-radius: 6px; }

	.timeline { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: 8px; }
	.timeline li { display: flex; flex-direction: column; gap: 4px; padding: 8px 12px; border-radius: 10px; background: var(--rv-sunk); }
	.timeline li p { margin: 0; }
	.timeline li.internal { background: transparent; border: 2px dashed var(--deep); }
	.timeline li.other { opacity: 0.7; }
	/* A note an admin or superadmin left for reviewers: gold on black in
	   every theme, and never faded, so nobody reviewing misses it. */
	.timeline li.admin-note { background: #000; border: 2px solid #ffd23f; box-shadow: 0 0 12px rgb(255 210 63 / 0.25); color: #f1eee8; --muted: #b9b3a8; opacity: 1; }
	.timeline li.admin-note .badge { background: rgb(255 255 255 / 0.16); color: #f1eee8; }
	.admin-tag { margin-right: 6px; padding: 0 8px; border-radius: 999px; background: #ffd23f; color: #000; font-weight: 600; }
	.pre { white-space: pre-wrap; }
	.tiny { font-size: 14px; padding: 0 8px; }

	/* Big enough for the app layout: nothing but the details scrolls, and the
	   rail's text boxes share whatever height is left. */
	@media (min-width: 1000px) and (min-height: 620px) {
		.review-page { height: 100dvh; overflow: hidden; }
		.body {
			min-height: 0;
			grid-template-columns: minmax(0, 1fr) minmax(0, 420px);
			grid-template-rows: auto minmax(0, 1fr);
			grid-template-areas: 'base rail' 'evidence rail';
		}
		.base { max-height: 42dvh; overflow-y: auto; scrollbar-width: thin; }
		.evidence { overflow-y: auto; min-height: 0; scrollbar-width: thin; }
		/* When the window's too short for every box at its smallest, the
		   rail scrolls rather than squashing them into each other. */
		.rail { border-bottom: 0; border-left: 1px solid var(--rv-line); min-height: 0; overflow-y: auto; scrollbar-width: thin; }
		.decision { min-height: auto; }
		.decision .form-b { flex: 1; }
		.decision .form-cols { flex: 1; }
		/* Only the lower text boxes share the leftover height; the reason
		   boxes above them (deflation, going over) keep their own size. */
		.decision .form-b .grow { flex: 1 1 0; }
		.decision .form-b .grow textarea { flex: 1; min-height: 44px; resize: none; }
		.decision .form-a .grow textarea { min-height: 52px; height: 52px; }
		.decision .grow :global(small) { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; flex: none; }
	}
	/* On short screens the text boxes need the room more than their hints do. */
	@media (min-width: 1000px) and (min-height: 620px) and (max-height: 860px) {
		.decision .grow :global(small) { display: none; }
		.decision .form-b .grow textarea { min-height: 36px; }
	}
</style>

