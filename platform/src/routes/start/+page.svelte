<script>
	// Getting started. Signed out, it's four questions that fill in a train
	// ticket, then signing in to put a name on it. Back from signing in, the
	// answers go to the backend, and the same page becomes the setup list,
	// which punches the ticket as each step gets done.
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import logo from '#lib/assets/crossing-hc.webp';
	import { api, get, signIn, signOut } from '#lib/api.js';
	import { event } from '#lib/analytics.js';
	import { session, refresh } from '#lib/session.svelte.js';
	import SplitFlapDisplay from '#lib/SplitFlapDisplay.svelte';
	import DevPanel from '#lib/DevPanel.svelte';
	import Ticket from '#lib/start/Ticket.svelte';
	import Questions from '#lib/start/Questions.svelte';
	import Setup from '#lib/start/Setup.svelte';
	import { GOAL_HOURS } from '#lib/format.js';
	import { blank, clear, firstOpen, load, save, toBody } from '#lib/start/answers.js';

	let answers = $state(blank());
	let phase = $state('loading'); // then 'questions' or 'setup'
	let setup = $state(null); // GET /onboarding
	let project = $state(''); // the name on the ticket, once it's a real one
	let marks = $state([]); // what's punched on the ticket, one after another
	let sending = $state(false);
	let error = $state('');

	// The question in the address, but never past the first unanswered one.
	const q = $derived.by(() => {
		const furthest = Math.min(firstOpen(answers), session.me ? 4 : 5);
		const wanted = page.url.searchParams.has('signin') ? 5 : Number(page.url.searchParams.get('q')) || 1;
		return Math.min(Math.max(1, Math.trunc(wanted)), furthest);
	});

	const BOARD = ['', 'Where to?', 'What cargo?', 'What speed?', 'Make your mark', 'Tickets, please'];
	const board = $derived(
		phase === 'loading' ? '' : phase === 'questions' ? BOARD[q] : setup.steps.every((s) => s.done) ? 'Departing now' : 'All aboard'
	);

	const ticket = $derived.by(() => {
		const t = setup?.ticket;
		const from = t ?? answers;
		const h = from.weekly_hours;
		const weeks = h ? Math.ceil(GOAL_HOURS / h) : 0;
		return {
			destination: from.destination,
			punch: from.punch,
			pace: h ? (from.destination === 'shop' ? `${h}h a week, ${h * 30} tickets` : `${h}h a week, ${GOAL_HOURS}h in ${weeks} wks`) : '',
			cargo: t ? project || 'A mystery crate' : answers.unsure ? 'A mystery crate' : answers.name.trim(),
			passenger: session.me ? (session.me.name_customized ? session.me.name : session.me.name.replace(/\s*\(dev\)$/, '')) : '',
			number: session.me?.id ?? null
		};
	});

	// Punch what's newly done, one at a time so each lands on its own.
	let punching = false;
	async function punch() {
		if (punching) return;
		punching = true;
		for (let id; (id = setup.steps.find((s) => s.done && !marks.includes(s.id))?.id); ) {
			await new Promise((r) => setTimeout(r, 450));
			marks.push(id);
		}
		punching = false;
	}

	async function show(state, fresh = false) {
		if (state.stage === 'done') return goto('/home', { replace: true });
		if (!fresh && phase !== 'setup') marks = state.steps.filter((s) => s.done).map((s) => s.id);
		setup = state;
		phase = 'setup';
		const projects = await get('/projects').catch(() => []);
		project = (projects.find((p) => p.id === state.ticket?.project_id) ?? projects[0])?.name ?? '';
		punch();
	}
	// fresh: ask Hackatime again instead of its answer from the last 30 seconds.
	const reload = async (fresh = false) => show(await get(fresh ? '/onboarding?fresh=1' : '/onboarding'));

	async function send() {
		error = '';
		sending = true;
		try {
			const state = await api('POST', '/onboarding', toBody(answers));
			event('Ticket Picked Up', { destination: answers.destination, project: !answers.unsure });
			await refresh();
			await show(state, true);
			clear();
			await goto('/start', { replace: true, keepFocus: true });
		} catch (e) {
			error = e.message;
			answers.signing = false;
			save(answers);
			if (phase === 'loading') {
				phase = 'questions';
				goto('/start?q=4', { replace: true });
			}
		} finally {
			sending = false;
		}
	}

	onMount(async () => {
		answers = load();
		let me;
		try {
			me = await refresh();
			if (me && me.onboarding !== 'new') {
				clear();
				if (me.onboarding === 'done') return goto('/home', { replace: true });
				return await reload();
			}
		} catch (e) {
			error = `Couldn't reach Crossroads: ${e.message}`;
		}
		// Back from signing in, with everything answered.
		if (me && answers.signing && firstOpen(answers) === 5) return send();
		answers.signing = false;
		phase = 'questions';
	});
</script>

<svelte:head><title>Get your ticket · Crossroads</title></svelte:head>

<div class="app-shell start">
	<header>
		<a class="brand" href="/"><img src={logo} alt="" width="46" height="46" />Crossroads</a>
		{#if session.me}
			<button class="link-btn" onclick={signOut}>Sign out</button>
		{:else if session.loaded}
			<button class="link-btn" onclick={() => signIn('/home')}><span class="wide">Been here before?&nbsp;</span>Sign in</button>
		{/if}
	</header>

	<div class="board" aria-hidden="true"><SplitFlapDisplay text={board || ' '} columns={15} size="md" centered flipSpeed={18} staggerDelay={14} /></div>

	<main class:setting-up={phase === 'setup'}>
		<div class="words">
			{#if phase === 'questions'}
				<Questions bind:answers {q} signedIn={!!session.me} onready={send} {sending} {error} />
			{:else if phase === 'setup'}
				<Setup state={setup} {reload} />
			{:else}
				<p role="status">Getting your ticket…</p>
			{/if}
		</div>
		<div class="ticket"><Ticket {...ticket} {marks} /></div>
	</main>
	{#if session.me}<DevPanel onchange={() => phase === 'setup' && reload()} />{/if}
</div>

<style>
	.start { display: flex; flex-direction: column; padding: 0 clamp(16px, 4vw, 64px) 72px; }
	header { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 16px 0; text-shadow: 0 1px 3px rgb(0 0 0 / 0.75); }
	.brand { display: inline-flex; align-items: center; gap: 14px; font-size: 38px; text-decoration: none; }
	header .link-btn { align-self: center; padding: 8px 0; font-size: 24px; text-underline-offset: 4px; }
	/* The board shrinks to fit the phone: 15 tiles, their gaps and the frame. */
	.board { --u: min(1px, calc((100vw - 48px) / 646)); align-self: center; margin: 6px 0 clamp(24px, 4.5vh, 52px); }
	main {
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(0, 0.92fr);
		gap: clamp(32px, 5vw, 88px);
		align-items: start;
		width: 100%;
		max-width: 1240px;
		margin: 0 auto;
		text-shadow: 0 1px 3px rgb(0 0 0 / 0.75);
	}
	.ticket { position: sticky; top: 32px; padding-top: 14px; rotate: 1.6deg; }
	/* The one button that moves the train along: the gold of the crossing sign. */
	.start :global(.btn.go) { padding: 9px 28px; color: #211a08; text-shadow: none; background: var(--new); border-radius: 12px; }
	.start :global(.btn.go:disabled) { color: var(--muted); background: var(--deep); }
	.start :global(.btn.ghost) { padding: 9px 22px; border-radius: 12px; }

	@media (max-width: 900px) {
		main { grid-template-columns: minmax(0, 1fr); gap: 28px; }
		.ticket { position: static; order: -1; width: min(100%, 460px); margin: 0 auto; padding: 0; rotate: 1deg; }
		.board { margin-bottom: 24px; }
	}
	@media (max-width: 520px) {
		.wide { display: none; }
		/* So Back and the sign-in button share a line. */
		.start :global(.actions .btn) { padding-inline: 14px; }
	}
</style>
