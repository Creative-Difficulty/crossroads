<script>
	
	import StampBox from '#lib/StampBox.svelte';
	import ProjectPostcard from '#lib/ProjectPostcard.svelte';
	import ShipPostcard from '#lib/ShipPostcard.svelte';
	import AssistantPrompt from '#lib/AssistantPrompt.svelte';
	import ProjectTimelapses from '#lib/ProjectTimelapses.svelte';
	import Journal from '#lib/Journal.svelte';
	import JournalModePicker from '#lib/JournalModePicker.svelte';
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, get, peek } from '#lib/api.js';
	import { event } from '#lib/analytics.js';
	import { session, refresh, isReviewer } from '#lib/session.svelte.js';
	import { hours, date, projectStatus, inReview, EFFECTS, MODE_NAMES, modeLock } from '#lib/format.js';

	// "NOV 4" for the postmark.

	// Opened again, the page starts from what it showed last time while it asks
	// Hackatime for the new numbers, instead of emptying to "Loading…".
	// (The backend leaves `stamps` out when there are none; the page wants a list.)
	const whole = (p) => (p ? { ...p, stamps: p.stamps ?? [] } : null);
	let project = $state(whole(peek(`/projects/${page.params.id}`)));
	let stamps = $state(peek('/special-stamps') ?? []);
	let error = $state('');
	let actionError = $state('');
	let busy = $state(false);
	let notes = $state(''); // for the reviewer, sent with the next ship
	let changes = $state(''); // a re-ship's: what changed since it was last approved

	async function load() {
		error = '';
		try {
			[project, stamps] = await Promise.all([get(`/projects/${page.params.id}`), get('/special-stamps')]);
			project.stamps ??= [];
			// Open the stamp box the first time there's something in it.
			if (!boxTouched) {
				// Only where it has room beside the page: on a laptop it would
				// sit on top of the Repo link and the Edit button.
				boxOpen = inBox.length > 0 && innerWidth >= BOX_CLEAR_WIDTH;
				boxTouched = true;
			}
		} catch (e) {
			// Someone else's project, which only its owner can open here.
			if (e.status === 404 && isReviewer()) return openShip();
			error = e.message;
		}
	}
	onMount(load);

	// Reviewers see it on its latest ship's review page instead, whatever
	// stage that's at, so the project links people send always lead somewhere.
	async function openShip() {
		try {
			const { submission_id } = await get(`/review/projects/${page.params.id}`);
			goto(`/review/${submission_id}`, { replace: true });
		} catch (e) {
			error = e.message;
		}
	}

	const latest = $derived(project?.submissions[0]);
	const isPending = $derived(inReview(latest?.status));
	// Approved before, so shipping it again is a re-ship, which says what changed.
	const reship = $derived(!!project?.submissions.some((sub) => sub.status === 'approved'));
	// Under an hour in minutes, since "0.7h" reads oddly: "40m", "1h". Rounded
	// down, or up for what's still to go, so the two never add up to the hour.
	const shortTime = (seconds, up = false) => (seconds < 3600 ? `${(up ? Math.ceil : Math.floor)(seconds / 60)}m` : hours(seconds));
	// Its time was counted again after it shipped (POST .../recount).
	const recounted = (sub) => new Date(sub.counted_at).getTime() !== new Date(sub.submitted_at).getTime();
	const shipLabels = { pending: 'In review', final_check: 'Final check', approved: 'Approved', rejected: 'Not approved' };
	const messageFrom = { note: 'Crossroads', comment: 'Comment', approval: 'Reviewer', final_check: 'Final check', rejection: 'Reviewer' };
	// ---- Stamps on the project ----
	// Stamps stuck on this project are part of it, so they're drawn for anyone
	// viewing it: profiles (/people/{id}) draw the same postcard without
	// letting them move. Only the owner can stick new ones on or move them, and
	// this page is the owner's, so canEdit is always true here.
	const canEdit = true;
	// Discount stamps go on things in the shop, so they aren't in a project's
	// box; nor is a Stamp of Excellence awarded to another project, since it
	// only goes on that one.
	const inBox = $derived(
		stamps.filter(
			(st) =>
				!st.project_id && !st.submission_id && !st.shop_item_id && st.type.effect !== 'shop_discount' && (!st.awarded_project_id || st.awarded_project_id === project?.id)
		)
	);
	// The Stamp of Excellence a reviewer gave this project, if it's on it: it
	// can come off again (backend/api/featured.go).
	const placed = $derived(project?.stamps ?? []);
	const award = $derived(placed.find((st) => st.award));
	let peeling = $state(false);
	async function takeOff(st) {
		if (!confirm(`Take ${st.type.name} off ${project.name}? It goes back in your stamp box, and you can stick it on this project again any time.`)) return;
		peeling = true;
		actionError = '';
		try {
			const back = await api('DELETE', `/special-stamps/${st.id}/placement`);
			project.stamps = project.stamps.filter((x) => x.id !== st.id);
			stamps = stamps.some((x) => x.id === st.id) ? stamps.map((x) => (x.id === st.id ? back : x)) : [back, ...stamps];
		} catch (err) {
			actionError = `Couldn't take the stamp off: ${err.message}`;
		} finally {
			peeling = false;
		}
	}
	const priority = $derived(!!latest && placed.some((st) => st.type.effect === 'priority_review' && st.submission_id === latest.id));
	const spiked = $derived(placed.some((st) => st.type.effect === 'stamp_multiplier'));
	const waitingExpress = $derived(placed.some((st) => st.type.effect === 'priority_review' && !st.submission_id));

	let innerWidth = $state(1440);
	let boxOpen = $state(false);
	let boxTouched = false;
	// The content column (1162px + padding) with a 300px stamp box clear of it on
	// each side, so the open box doesn't cover the page.
	const BOX_CLEAR_WIDTH = 1900;
	let board = $state(); // the postcard stamps stick on
	let drag = $state(null); // a stamp being dragged out of the box
	let toPlace = $state(null); // { stamp, x, y } waiting for the warning popup
	let placeDialog = $state();
	let placeError = $state('');
	let placing = $state(false);

	// Where a screen point lands on the board, 0-1 each way, or null if off it.
	function boardPoint(cx, cy, clamp = false) {
		const r = board?.getBoundingClientRect();
		if (!r) return null;
		const x = (cx - r.left) / r.width;
		const y = (cy - r.top) / r.height;
		if (clamp) return { x: Math.min(Math.max(x, 0), 1), y: Math.min(Math.max(y, 0), 1) };
		return x < 0 || x > 1 || y < 0 || y > 1 ? null : { x, y };
	}

	// Dragging a stamp out of the box: a copy follows the pointer, and letting
	// go over the card asks before sticking it on. A press without a drag is
	// a click, which StampBox turns into onpick.
	function startBoxDrag(stamp, e) {
		if (e.button !== 0) return;
		const el = e.currentTarget;
		el.setPointerCapture(e.pointerId);
		drag = { stamp, cx: e.clientX, cy: e.clientY, sx: e.clientX, sy: e.clientY, moved: false, over: false };
		const move = (ev) => {
			drag.cx = ev.clientX;
			drag.cy = ev.clientY;
			if (Math.hypot(ev.clientX - drag.sx, ev.clientY - drag.sy) > 6) drag.moved = true;
			drag.over = !!boardPoint(ev.clientX, ev.clientY);
		};
		const up = (ev) => {
			el.removeEventListener('pointermove', move);
			el.removeEventListener('pointerup', up);
			el.removeEventListener('pointercancel', up);
			const d = drag;
			drag = null;
			if (!d?.moved) return;
			el.dataset.dragged = '1';
			const at = ev.type === 'pointerup' ? boardPoint(ev.clientX, ev.clientY) : null;
			if (at) askToPlace(d.stamp, at.x, at.y);
		};
		el.addEventListener('pointermove', move);
		el.addEventListener('pointerup', up);
		el.addEventListener('pointercancel', up);
	}

	// Clicking (or Enter on) a stamp in the box: same popup, at a free-ish spot.
	const pickStamp = (stamp) => askToPlace(stamp, 0.15 + Math.random() * 0.7, 0.15 + Math.random() * 0.55);

	function askToPlace(stamp, x, y) {
		placeError = '';
		toPlace = { stamp, x, y }; // it goes on at its own tilt
		placeDialog.showModal();
	}

	async function confirmPlace(e) {
		e.preventDefault();
		placing = true;
		placeError = '';
		try {
			const { stamp, x, y } = toPlace;
			const stuck = await api('POST', `/special-stamps/${stamp.id}/placement`, { project_id: project.id, x, y });
			project.stamps = [...project.stamps, stuck];
			stamps = stamps.map((st) => (st.id === stamp.id ? { ...st, project_id: project.id, submission_id: stuck.submission_id } : st));
			placeDialog.close();
		} catch (err) {
			placeError = err.message;
		} finally {
			placing = false;
		}
	}

	// Moving a stamp that's already on the card, by pointer or arrow keys.
	function startMove(st, e) {
		if (!canEdit || e.button !== 0) return;
		const el = e.currentTarget;
		el.setPointerCapture(e.pointerId);
		const from = { x: st.x, y: st.y };
		let moved = false;
		const move = (ev) => {
			const at = boardPoint(ev.clientX, ev.clientY, true);
			if (!at) return;
			moved = true;
			st.x = at.x;
			st.y = at.y;
		};
		const up = () => {
			el.removeEventListener('pointermove', move);
			el.removeEventListener('pointerup', up);
			el.removeEventListener('pointercancel', up);
			if (moved && (st.x !== from.x || st.y !== from.y)) saveSpot(st, from);
		};
		el.addEventListener('pointermove', move);
		el.addEventListener('pointerup', up);
		el.addEventListener('pointercancel', up);
	}

	let nudgeTimer;
	function nudge(st, e) {
		if (st.award && (e.key === 'Delete' || e.key === 'Backspace')) {
			e.preventDefault();
			return takeOff(st);
		}
		const step = e.shiftKey ? 0.08 : 0.02;
		const d = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] }[e.key];
		if (!d) return;
		e.preventDefault();
		const from = { x: st.x, y: st.y };
		st.x = Math.min(Math.max(st.x + d[0], 0), 1);
		st.y = Math.min(Math.max(st.y + d[1], 0), 1);
		clearTimeout(nudgeTimer);
		nudgeTimer = setTimeout(() => saveSpot(st, from), 400);
	}

	async function saveSpot(st, from) {
		try {
			await api('POST', `/special-stamps/${st.id}/placement`, { project_id: project.id, x: st.x, y: st.y });
		} catch (err) {
			st.x = from.x;
			st.y = from.y;
			actionError = `Couldn't move the stamp: ${err.message}`;
		}
	}
	// Where its time comes from now: Hackatime for software and Lapse /
	// Hackatime, otherwise its journal. A project a reviewer moved to hardware,
	// or one from before journals, has no way yet: its maker picks one here. Until the project's committed
	// to it (journal_mode_fixed), they can switch it here too.
	const fromHackatime = $derived(!project?.hardware || project.journal_mode === 'hackatime');
	const unchosen = $derived(!!project?.hardware && !project.journal_mode);
	const switchable = $derived(!!project?.hardware && !!project.journal_mode && !project.journal_mode_fixed && !project.resubmit_blocked && !isPending);
	// Nothing picked for them: they choose, and confirm, themselves. null
	// shows the mode it has.
	let mode = $state(null);
	// A journal entry with changes that aren't saved: shipping would take it
	// without them.
	let editing = $state(false);
	async function pickMode() {
		// JOURNAL.md mode also means only a reviewer can move it to software.
		const kind = mode === 'journal_md' && !project.kind_locked ? " While it's in JOURNAL.md mode, only a reviewer can move it to software." : '';
		// Its Hackatime projects stayed linked, so picking Lapse fixes the mode
		// at once rather than at a first link.
		const linked = project.locked_hackatime_projects ?? [];
		const lock = mode === 'hackatime' && linked.length
			? `That fixes it right away, since ${linked.join(' and ')} ${linked.length === 1 ? 'is' : 'are'} linked.`
			: modeLock(mode);
		if (!confirm(`Track this project's time with ${MODE_NAMES[mode]}? ${lock}${kind}`)) return;
		actionError = '';
		busy = true;
		try {
			await api('PATCH', `/projects/${project.id}`, { journal_mode: mode });
			mode = null;
			await load();
		} catch (e) {
			actionError = e.message;
		} finally {
			busy = false;
		}
	}
	// Time not shipped yet: on Hackatime, or in its journal.
	const unshipped = $derived(project?.unsubmitted_seconds);
	// "Ship #N", as the ship postcards below number them (the first is #1).
	const shipNo = (s) => `Ship #${project.submissions.length - project.submissions.indexOf(s)}`;
	// A ship whose time came the other way: from Hackatime on a project whose
	// time comes from its journal, or the other way round. Only a reviewer's
	// move makes one, or an old hardware project's Hackatime ships.
	const otherWay = (s) => s.journal === fromHackatime;
	// Time spent on it: what its way of tracking counts now (Hackatime, or its
	// journal), plus what its ships from before a reviewer moved it (or from
	// before journals) claimed the other way, which still count on those
	// ships. A JOURNAL.md claims none.
	const spent = $derived.by(() => {
		if (!project) return null;
		const now = fromHackatime ? (project.hackatime_seconds ?? 0) : (project.journal ?? []).reduce((t, e) => t + e.seconds, 0);
		const ships = project.submissions.filter((s) => otherWay(s) && !s.journal_md && s.status !== 'rejected');
		const before = ships.reduce((t, s) => t + s.new_seconds, 0);
		return { now, before, from: fromHackatime ? 'your journal' : 'Hackatime', by: ships.map(shipNo).join(' and ') };
	});
	const missing = $derived(
		project
			? [
					!project.description && 'a description',
					!project.repo_url && 'a repo link',
					!project.demo_url && 'a demo link',
					!project.screenshot_url && 'a screenshot',
					!project.category && !project.hardware && 'a category',
					!project.hackatime_projects.length && fromHackatime && 'a Hackatime project'
				].filter(Boolean)
			: []
	);

	const unsaved = 'You\'re changing a journal entry. Save it or cancel first, or this goes without your changes.';
	async function ship() {
		if (editing) return void (actionError = unsaved);
		actionError = '';
		busy = true;
		try {
			await api('POST', `/projects/${project.id}/submissions`, { notes_for_reviewers: notes, changes });
			event('Project Shipped', { hardware: !!project.hardware });
			notes = changes = '';
			await load();
		} catch (e) {
			actionError = e.message;
			if (e.status === 409) await load();
		} finally {
			busy = false;
		}
	}

	// Adds the time tracked since shipping to the ship waiting for review. It
	// keeps its place in the queue.
	async function recount() {
		if (editing) return void (actionError = unsaved);
		actionError = '';
		busy = true;
		try {
			await api('POST', `/projects/${project.id}/submissions/${latest.id}/recount`);
			await load();
		} catch (e) {
			actionError = e.message;
			if (e.status === 409) await load();
		} finally {
			busy = false;
		}
	}

	async function remove() {
		if (!confirm(`Delete ${project.name}? This can't be undone.`)) return;
		try {
			await api('DELETE', `/projects/${project.id}`);
			await refresh();
			goto('/home');
		} catch (e) {
			actionError = e.message;
		}
	}
</script>

<svelte:window bind:innerWidth />

{#if error}
	<p class="callout warn">{error}</p>
	<p><a href="/home">Back home</a></p>
{:else if !project}
	<!-- The postcard's place and shape while it loads (it asks Hackatime, so it
	     can take a moment), so the page doesn't start as one line of text. -->
	<div class="ghost-card" role="status"><span>Loading your project…</span></div>
{:else}
	{@const s = projectStatus(project)}
	<div class="stack-lg">
		<div class="stack">
			<!-- The project as a postcard (lib/ProjectPostcard.svelte). Special
			     stamps stick anywhere on it, and are moved by dragging them. -->
			<ProjectPostcard
				{project}
				status={s}
				stamps={placed}
				heading="h1"
				headingId="project-name"
				editable={canEdit}
				onstampdown={startMove}
				onstampkey={nudge}
				receiving={drag?.moved}
				over={drag?.over}
				bind:board
			/>
			<div class="row card-actions">
				{#if award}<button class="btn ghost" disabled={peeling} onclick={() => takeOff(award)}>Take off the {award.type.name}</button>{/if}
				{#if !project.resubmit_blocked}<a class="btn ghost" href="/projects/{project.id}/edit">Edit project</a>{/if}
				{#if !project.submissions.length}<button class="btn danger" onclick={remove}>Delete</button>{/if}
			</div>
			<!-- It tracked on Hackatime before journals: its next ship counts what's left of that, once. -->
			{#if project.legacy_hackatime_cutoff && !unchosen}
				{@const cutoff = new Date(project.legacy_hackatime_cutoff).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })}
				<p class="callout info">Your time on this project comes from a JOURNAL.md in your repo now, so start one and write down your work as you go.{project.legacy_hackatime_seconds ? ` Your ${hours(project.legacy_hackatime_seconds)} on Hackatime from before ${cutoff} counts once, on your next ship. After it, Hackatime doesn't count on this hardware project.` : ` Hackatime doesn't count on this hardware project.`}</p>
			{/if}

			<div class="grid-halves">
				<section class="panel">
					<div class="panel-head">Ship it</div>
					<div class="panel-body compact">
						<span class="small muted">{project.journal_md
								? 'A reviewer reads the JOURNAL.md in your repo, checks your design and sets the hours for your new work. Approved hours pay tickets.'
								: project.hardware && fromHackatime
								? 'A reviewer checks your design and approves the new hours you tracked on Hackatime. Approved hours pay tickets.'
								: unchosen
								? 'A reviewer checks your design and approves your new hours. Approved hours pay tickets.'
								: project.hardware
								? 'A reviewer reads your journal, checks your design and approves the hours you journaled. Approved hours pay tickets.'
								: 'A reviewer tries your project and approves the new hours you tracked on it. Approved hours pay tickets.'}</span>
						{#if latest?.status === 'final_check'}
							<p class="callout info small">A reviewer approved {hours(latest.approved_seconds)}. It's waiting for a final check; your tickets are paid once it's signed off. You can ship again after that.</p>
						{:else if isPending}
							<p class="callout info small">Waiting for review since {date(latest.submitted_at)}{priority ? ', with priority review from your Express stamp' : ''}. The result shows up below.</p>
							<!-- Only time from where this ship's came from: a ship a reviewer
							     moved keeps what it claimed. -->
							{#if latest.status === 'pending' && unshipped && !otherWay(latest)}
								<p>You've {fromHackatime ? 'tracked' : 'journaled'} <span class="big">{hours(unshipped)}</span> more since you shipped. Add it to this ship and it keeps its place in the queue.</p>
								<div class="row"><button class="btn primary" disabled={busy} onclick={recount}>{busy ? 'Adding…' : `Add ${hours(unshipped)}`}</button></div>
							{/if}
						{:else if project.resubmit_blocked}
							<p class="callout warn small">Sorry, this project was rejected and can't be shipped again or changed :( The reason is on its last ship below. If you think that's a mistake, ask an organizer.</p>
						{:else if unchosen}
							{#if project.moved_by_reviewer_at}
								<p class="callout info small">A reviewer moved this project to hardware. Pick how it tracks its time before you ship it again.</p>
							{:else}
								<p class="callout info small">Hardware projects can track time in a journal now. Pick how this one does before you ship it{project.submissions.length ? ' again' : ''}.</p>
								{#if project.legacy_hackatime_cutoff}
									<p class="small">{project.legacy_hackatime_seconds ? `It has ${hours(project.legacy_hackatime_seconds)} on Hackatime that you haven't shipped.` : 'It has Hackatime projects linked.'} With Lapse / Hackatime, they keep counting like before. With a JOURNAL.md, time from before {new Date(project.legacy_hackatime_cutoff).toLocaleDateString(undefined, { month: 'short', day: 'numeric' })} counts once, on your next ship. With your journal on Crossroads, Hackatime time you haven't shipped doesn't count.</p>
								{/if}
							{/if}
							<JournalModePicker bind:mode />
							<div class="row"><button class="btn primary" disabled={busy || !mode} onclick={pickMode}>{busy ? 'Saving…' : 'Pick this'}</button></div>
						{:else if missing.length}
							<p class="callout warn small">Before you can ship, add {missing.length > 1 ? `${missing.slice(0, -1).join(', ')} and ${missing.at(-1)}` : missing[0]}. <a href="/projects/{project.id}/edit">Edit project</a></p>
						{:else if project.hackatime_error}
							<p class="callout warn small">{project.hackatime_error}</p>
						{:else if !unshipped && project.hardware && project.journal_mode === 'crossroads'}
							<p class="callout info small">No new journal time to ship. Write a journal entry about what you did below, then ship.</p>
						{:else if !unshipped && !project.journal_md}
							<p class="callout info small">No new time to ship. Keep building, then ship again.</p>
						{:else if unshipped < (project.min_ship_seconds ?? 0)}
							<p class="callout info small">A ship needs at least {shortTime(project.min_ship_seconds)} of new time. You've {fromHackatime ? 'tracked' : 'journaled'} {shortTime(unshipped)} so far: {shortTime(project.min_ship_seconds - unshipped, true)} to go. Keep building, then ship it.</p>
						{:else}
							{#if !project.journal_md}
								<p><span class="big">{hours(unshipped)}</span> of new {fromHackatime ? 'time' : 'journal time'} goes to review.</p>
							{/if}
							{#if project.hardware}<p class="small">Before you ship, check your repo against the <a href="/guides/hardware/shipping-design">shipping guide</a>.</p>{/if}
							{#if waitingExpress}<p class="small">Your Express stamp gives this ship priority review.</p>{/if}
							{#if reship}
								<label class="field notes">
									<span>What changed since it was last approved?</span>
									<textarea maxlength="500" required bind:value={changes} placeholder="A few lines on what you added or fixed, so the reviewer knows what to look at."></textarea>
								</label>
							{/if}
							<label class="field notes">
								<span>Notes for reviewers <em>optional</em></span>
								<textarea maxlength="2000" bind:value={notes} placeholder="Anything that helps them try it: a test login, what to look at."></textarea>
							</label>
							<div class="row"><button class="btn primary" disabled={busy || (reship && !changes.trim())} onclick={ship}>{#if busy}<span class="spinner" aria-hidden="true"></span>Shipping…{:else}{reship ? 'Re-ship' : project.submissions.length ? 'Ship again' : 'Ship'}{/if}</button></div>
						{/if}
						{#if !isPending && !project.resubmit_blocked && session.me?.assistants}<AssistantPrompt kind="ship_project" projectId={project.id} compact />{/if}
						{#if spiked}<p class="small">Golden Spike: approved ships of this project earn 10% more tickets.</p>{/if}
						{#if actionError}<p class="callout warn small">{actionError}</p>{/if}
					</div>
				</section>

				<section class="panel">
					<div class="panel-head">Hours</div>
					<div class="panel-body">
						<div class="grid-halves" style="gap: 12px">
							<!-- "Time" when it adds up both kinds, so "Journaled" is only ever
							     journal time and "Tracked" only Hackatime's. -->
							{#if !project.journal_md || spent.before}<div class="tile"><span class="label">{spent.before ? 'Time' : fromHackatime ? 'Tracked' : unchosen ? 'Time' : 'Journaled'}</span><span class="value">{hours(spent.now + spent.before)}</span></div>{/if}
							<div class="tile" class:whole={project.journal_md && !spent.before}><span class="label">Approved</span><span class="value">{hours(project.approved_seconds)}</span></div>
						</div>
						{#if spent.before}<span class="small muted">{project.journal_md ? 'From' : `Including ${hours(spent.before)} from`} {spent.from}, claimed by {spent.by} {project.moved_by_reviewer_at ? 'before a reviewer moved it' : 'before journals'}.</span>{/if}
						{#if unshipped != null && !project.resubmit_blocked}<span class="small">{hours(unshipped)} not shipped yet.</span>{/if}
						{#if project.journal_md}
							<span class="small muted">Your reviewer sets the hours from your JOURNAL.md.</span>
						{:else if unchosen && isPending}
							<span class="small muted">You can pick how this project tracks its time once {shipNo(latest)} has been reviewed.</span>
						{:else if unchosen}
							<span class="small muted">Pick how this project tracks its time first.</span>
						{:else if !fromHackatime}
							<span class="small muted">This project's time comes from your journal, not Hackatime.</span>
						{:else}
							<div class="pill-row">
								{#each project.hackatime_projects as h}<span class="badge">{h}</span>{:else}<span class="small muted">No Hackatime projects linked.{#if !isPending}{' '}<a href="/projects/{project.id}/edit">Link some</a>{/if}</span>{/each}
							</div>
							<button class="link-btn small muted" onclick={load}>Refresh from Hackatime</button>
						{/if}
					</div>
				</section>
			</div>
			{#if switchable}
				<section class="panel">
					<div class="panel-head">Time tracking</div>
					<div class="panel-body compact">
						<span class="small muted">{modeLock(project.journal_mode)}</span>
						<JournalModePicker bind:mode={() => mode ?? project.journal_mode, (m) => (mode = m)} />
						<div class="row"><button class="btn primary" disabled={busy || !mode || mode === project.journal_mode} onclick={pickMode}>{busy ? 'Saving…' : 'Switch to this'}</button></div>
					</div>
				</section>
			{/if}
			{#if project.hardware}{#key fromHackatime}<ProjectTimelapses {project} locked={isPending} leftover={!fromHackatime} />{/key}{/if}
		</div>

		<!-- Any other project shows a journal from when it kept one, read-only. -->
		{#if (project.hardware && ['crossroads', 'journal_md'].includes(project.journal_mode)) || project.journal?.length}<Journal {project} onchange={load} bind:editing />{/if}

		<section class="stack ships">
			<h2>Ships</h2>
			{#each project.submissions as sub, i}
				{@const label = shipLabels[sub.status] ?? sub.status}
				<!-- The reviewer's note on the message side. -->
				<ShipPostcard id={sub.id} number={project.submissions.length - i} status={sub.status} {label} hours={hours(sub.approved_seconds ?? (sub.journal_md ? null : sub.new_seconds))} when={sub.reviewed_at ?? sub.submitted_at} stuck={!!(sub.notes_for_reviewers || sub.changes)}>
					{#if sub.status === 'final_check'}
						<p class="note">A reviewer approved {hours(sub.approved_seconds)}. A final check comes next, then your tickets are paid.</p>
					{/if}
					{#if sub.messages?.length}
						{#each sub.messages as m}
							<p class="note">“{m.message}”</p>
							<span class="sign">{messageFrom[m.kind] ?? 'Reviewer'} · {date(m.created_at)}</span>
						{/each}
					{:else if sub.feedback}
						<p class="note">“{sub.feedback}”</p>
						<span class="sign">Your reviewer</span>
					{:else if sub.status === 'final_check'}
						<!-- said above -->
					{:else if sub.status === 'pending'}
						<p class="note">{sub.journal_md ? 'A reviewer will read your JOURNAL.md soon.' : sub.journal ? 'A reviewer will read your journal and check your design soon.' : 'A reviewer will try your project soon.'} Keep building while you wait.</p>
					{:else if sub.status === 'approved'}
						<p class="note">Approved. The reviewer left no notes.</p>
					{:else}
						<p class="note">Not approved this time. You can ship this time again.</p>
					{/if}
					{#snippet lines()}
						<div><dt>Status</dt><dd>{label}</dd></div>
						{#if sub.journal_md && sub.status !== 'rejected'}
							<div><dt>Hours</dt><dd>Set by your reviewer</dd></div>
						{:else if !sub.journal_md}
							<div><dt>Claimed</dt><dd>{hours(sub.new_seconds)}</dd></div>
						{/if}
						{#if sub.approved_seconds != null}<div><dt>Approved</dt><dd>{hours(sub.approved_seconds)}</dd></div>{/if}
						{#if sub.journal}
							<div><dt>From</dt><dd>{sub.journal_md ? 'JOURNAL.md' : 'Journal'}{sub.legacy_hackatime_seconds ? ` + ${hours(sub.legacy_hackatime_seconds)} on Hackatime from before journals` : ''}</dd></div>
						{:else}
							<div><dt>Hackatime</dt><dd>{sub.hackatime_projects.join(', ')}</dd></div>
						{/if}
						<div><dt>Shipped</dt><dd>{date(sub.submitted_at)}</dd></div>
						{#if recounted(sub)}<div><dt>Time added</dt><dd>{date(sub.counted_at)}</dd></div>{/if}
					{/snippet}
					{#snippet sticky()}
						<!-- What they wrote for the reviewer, stuck on the card's bottom-left corner. -->
						{#if sub.changes}
							<span class="sticky-for">What changed</span>
							<p>{sub.changes}</p>
						{/if}
						{#if sub.notes_for_reviewers}
							<span class="sticky-for">For your reviewer</span>
							<p>{sub.notes_for_reviewers}</p>
						{/if}
					{/snippet}
				</ShipPostcard>
			{:else}
				<p class="muted">Not shipped yet.</p>
			{/each}
		</section>
	</div>

	{#if canEdit}
		<StampBox stamps={inBox} bind:open={boxOpen} ondragstart={startBoxDrag} onpick={pickStamp} />
	{/if}

	<!-- The stamp following the pointer while it's dragged out of the box. -->
	{#if drag?.moved && drag.stamp.type.image_url}
		<img class="drag-ghost" class:over={drag.over} src={drag.stamp.type.image_url} alt="" style="left: {drag.cx}px; top: {drag.cy}px" />
	{/if}

	<dialog bind:this={placeDialog} class="place-dialog" aria-labelledby="place-title" onclose={() => (toPlace = null)}>
		{#if toPlace}
			<form class="stack" method="dialog" onsubmit={confirmPlace}>
				<div class="place-head">
					{#if toPlace.stamp.type.image_url}<img src={toPlace.stamp.type.image_url} alt="" />{/if}
					<div class="stack-sm">
						<h2 id="place-title">Stick {toPlace.stamp.type.name} on {project.name}?</h2>
						<p>{EFFECTS[toPlace.stamp.type.effect]?.long ?? ''}</p>
					</div>
				</div>
				{#if toPlace.stamp.awarded_project_id}
					<p class="callout info">A reviewer awarded this stamp to {project.name}. You can move it around, take it off and stick it back on, but only ever on this project.</p>
				{:else}
					<p class="callout warn">Once a stamp is on a project, it stays there. You can move it around this project, but you can't take it off or move it to a different project.</p>
				{/if}
				{#if placeError}<p class="callout warn" role="alert">{placeError}</p>{/if}
				<div class="row" style="justify-content: flex-end">
					<button type="button" class="btn ghost" onclick={() => placeDialog.close()}>Cancel</button>
					<button class="btn primary" disabled={placing}>{placing ? 'Sticking…' : 'Stick it on'}</button>
				</div>
			</form>
		{/if}
	</dialog>
{/if}

<style>
	.ghost-card { display: grid; place-items: center; aspect-ratio: var(--postcard-ratio); border-radius: 4px; background: rgb(240 232 215 / 0.14); color: var(--muted); }

	.card-actions { justify-content: flex-end; }
	.tile.whole { grid-column: 1 / -1; }
	.card-actions .btn.ghost { box-shadow: inset 0 0 0 2px var(--head); }

	/* ---- Ships as postcards ---- */
	.notes textarea { min-height: 100px; }
	.ships { align-items: center; }
	/* ---- A stamp dragged out of the box ---- */
	.drag-ghost {
		position: fixed;
		z-index: 40;
		height: 110px;
		width: auto;
		translate: -50% -50%;
		rotate: -6deg;
		pointer-events: none;
		opacity: 0.85;
		filter: drop-shadow(0 10px 18px rgb(0 0 0 / 0.6));
	}
	.drag-ghost.over { opacity: 1; rotate: 0deg; }

	.place-dialog {
		width: min(560px, calc(100vw - 32px));
		padding: 24px 28px;
		color: var(--text);
		background: var(--row-bg);
		border: 0;
		border-radius: var(--radius);
		box-shadow: 0 24px 60px rgb(0 0 0 / 0.6);
		text-shadow: none;
	}
	.place-dialog::backdrop { background: rgb(0 0 0 / 0.7); }
	.place-dialog .btn.ghost { box-shadow: inset 0 0 0 2px var(--head); }
	.place-head { display: flex; align-items: center; gap: 18px; }
	.place-head img { height: 110px; width: auto; flex: none; rotate: -4deg; filter: drop-shadow(0 4px 8px rgb(0 0 0 / 0.5)); }
	.place-head h2 { font-size: 34px; }
</style>
