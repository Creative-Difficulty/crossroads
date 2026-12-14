<script>
	import { onMount } from 'svelte';
	import { get, peek } from '#lib/api.js';
	import Station from '#lib/Station.svelte';
	import HomeCar from '#lib/cars/HomeCar.svelte';
	import BoxTakeover from '#lib/BoxTakeover.svelte';
	import DerbyPick from '#lib/DerbyPick.svelte';
	import DerbyStatus from '#lib/DerbyStatus.svelte';
	import DerbyHorseshoe from '#lib/DerbyHorseshoe.svelte';
	import FeaturedTrain from '#lib/FeaturedTrain.svelte';
	import { hours, projectStatus } from '#lib/format.js';
	import { eventPoll, retractVote } from '#lib/eventpoll.svelte.js';
	import { session } from '#lib/session.svelte.js';

	// Everything starts from what the last visit showed (null the first time),
	// and onMount asks again.
	const ticketIn = (items) => items?.find((i) => i.kind === 'ticket') ?? null;
	let projects = $state(peek('/projects') ?? null);
	// project id → GET /projects/{id}, for unshipped time
	let details = $state(Object.fromEntries((peek('/projects') ?? []).map((p) => [p.id, peek(`/projects/${p.id}`)]).filter(([, d]) => d)));
	let boxes = $state(peek('/boxes') ?? null);
	let specialStamps = $state(peek('/special-stamps') ?? []);
	let ticket = $state(ticketIn(peek('/shop/items')));
	// The review derby (GET /derby): a board to pick a reviewer from comes
	// down until they have, and then their pick's rank sits under the train.
	// A horseshoe in the corner brings back whichever they've put away.
	let derby = $state(peek('/derby') ?? null);
	let hackatimeError = $state('');
	let error = $state('');

	onMount(async () => {
		try {
			[projects, boxes, specialStamps] = await Promise.all([get('/projects'), get('/boxes'), get('/special-stamps')]);
		} catch (e) {
			error = e.message;
			return;
		}
		// The bar's goal is what their ticket costs now, which goes up in batches.
		get('/shop/items')
			.then((items) => (ticket = ticketIn(items)))
			.catch(() => {});
		get('/derby')
			.then((d) => (derby = d))
			.catch(() => {}); // Home works without it
		// Check Hackatime early: nothing else works until it can be read.
		get('/hackatime/projects').catch((e) => (hackatimeError = e.message));
		// Unshipped time needs each project's live Hackatime numbers.
		for (const p of projects) {
			if (p.hackatime_projects.length) get(`/projects/${p.id}`).then((d) => (details[p.id] = d)).catch(() => {});
		}
	});

	// Once the takeover opens something, so it and the box count catch up.
	function reloadGifts() {
		Promise.all([get('/boxes'), get('/special-stamps')])
			.then(([b, s]) => ([boxes, specialStamps] = [b, s]))
			.catch(() => {});
	}

	// Taking back their event date vote: the poll opens again above the
	// train, so they're taken up to it.
	let retracting = $state(false);
	let pollError = $state('');
	async function retract() {
		retracting = true;
		pollError = '';
		try {
			await retractVote();
			scrollTo({ top: 0, behavior: matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth' });
		} catch (e) {
			pollError = e.message;
		} finally {
			retracting = false;
		}
	}
</script>

{#if projects && boxes}<BoxTakeover {boxes} stamps={specialStamps} {projects} onopened={reloadGifts} />{/if}
<!-- The review derby's board comes down for anyone who still has a pick to make this week. -->
<DerbyPick bind:derby />
<DerbyHorseshoe {derby} />

<div class="stack-lg">
	{#if error}<p class="callout warn">{error}</p>{/if}

	<!-- The dashboard is the front car of the train in the layout. -->
	<Station name="home">
		<HomeCar live {projects} {details} {boxes} {ticket} />
	</Station>

	<DerbyStatus {derby} />

	{#if eventPoll.voted}
		<p class="row small muted">
			<span>You voted for the trip to leave on <strong>{eventPoll.voted.label}</strong>.</span>
			{#if !eventPoll.closed}<button class="btn small" disabled={retracting} onclick={retract}>Retract my vote</button>{/if}
			{#if pollError}<span class="poll-error" role="alert">{pollError}</span>{/if}
		</p>
	{/if}

	{#if hackatimeError}
		<section class="callout warn" role="alert">
			<strong>We can't read your Hackatime yet</strong>
			<span class="small">{hackatimeError}</span>
			<span class="small">Fix it on <a href="https://auth.hackclub.com" target="_blank" rel="noreferrer">Hack Club Auth</a> or <a href="https://hackatime.hackclub.com" target="_blank" rel="noreferrer">Hackatime</a>. Your hours can't count until this works.</span>
		</section>
	{/if}

	<section class="stack your-projects" data-press>
		<div class="row between">
			<h2>Your Projects</h2>
			<div class="row">
				<!-- Their profile: their projects and stamps as other people see them. -->
				{#if session.me}<a class="btn car" href="/people/{session.me.id}">Your profile</a>{/if}
				<a class="btn primary" href="/projects/new">New Project</a>
			</div>
		</div>
		{#if projects === null}
			<!-- Two rows' worth of space while the list loads, so what's under it
			     doesn't jump when it arrives. -->
			<div class="project-row ghost" role="status"><span class="visually-hidden">Loading your projects…</span></div>
			<div class="project-row ghost" aria-hidden="true"></div>
		{:else if projects.length === 0}
			<a class="card dashed" href="/projects/new">
				<span>No projects yet</span>
				<span class="small muted">Create one and link your Hackatime projects to it. Ship it when it works to get its hours approved.</span>
			</a>
		{:else}
			{#each projects as p}
				{@const s = projectStatus(p)}
				<a class="project-row" href="/projects/{p.id}">
					<span class="stack-sm">
						<span class="name">{p.name}</span>
						<span class="meta">{hours(p.approved_seconds)} {p.resubmit_blocked ? 'forfeited' : 'approved'}{#if details[p.id]?.unsubmitted_seconds} · {hours(details[p.id].unsubmitted_seconds)} not shipped{/if}</span>
					</span>
					<span class="badge {s.tone}">{s.label}</span>
				</a>
			{/each}
		{/if}
		<p class="small"><a href="/people/projects">See what everyone else is building</a></p>
	</section>

	<!-- Projects reviewers gave the Stamp of Excellence, rolling past. Its
	     mountains rise up behind the list above. -->
	<FeaturedTrain />
</div>

<style>
	/* Above the featured train's mountains, which start up behind it. */
	.your-projects { position: relative; z-index: 1; }
	/* The same size as New Project, in the train car's colours. */
	.btn.car { background: var(--car-bg); color: #fff; border-radius: 12px; }
	/* A project row's size with nothing in it yet. Still, not shimmering. */
	.ghost { min-height: 110px; opacity: 0.45; }
	.poll-error { color: var(--warn); }
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
	@media (max-width: 820px) {
		.ghost { min-height: 102px; }
	}
</style>
