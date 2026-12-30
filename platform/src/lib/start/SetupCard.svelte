<script>
	// What's left of setting up, on Home, for people who have a ticket and
	// haven't finished (session.me.onboarding is 'setup'). /start has it all.
	import { api, get, peek } from '../api.js';
	import { refresh } from '../session.svelte.js';
	import { PUNCHES, SPOTS } from './punches.js';

	const NEXT = {
		slack: 'link your Slack',
		hackatime: 'set up Hackatime, so your hours count',
		project: 'start a project',
		link: 'count your Hackatime time toward your project',
		profile: 'choose the name people see'
	};
	let state = $state(peek('/onboarding') ?? null);
	let error = $state('');
	$effect(() => {
		get('/onboarding').then((s) => (state = s)).catch(() => {}); // Home works without it
	});
	const left = $derived(state?.steps.filter((s) => !s.done) ?? []);
	const needed = $derived(left.some((s) => s.required));

	async function finish() {
		error = '';
		try {
			await api('POST', '/onboarding/finish');
			await refresh();
		} catch (e) {
			error = e.message;
		}
	}
</script>

{#if state?.ticket && state.steps.length}
	<section class="setup-card" aria-labelledby="setup-title">
		<div class="punches" aria-hidden="true">
			{#each state.steps as s}
				<svg viewBox="0 0 24 24" class:done={s.done}><title>{SPOTS[s.id]}</title><path d={PUNCHES[state.ticket.punch].path} /></svg>
			{/each}
		</div>
		<div class="text">
			<h2 id="setup-title">{left.length ? `${state.steps.length - left.length} of ${state.steps.length} punched` : 'Your ticket is fully punched'}</h2>
			<p>{left.length ? `Next: ${NEXT[left[0].id]}.` : "That's everything set up."}</p>
			{#if error}<p role="alert">{error}</p>{/if}
		</div>
		<div class="row">
			{#if !needed}<button class="link-btn" onclick={finish}>{left.length ? 'Skip the rest' : 'Put it away'}</button>{/if}
			{#if left.length}<a class="btn" href="/start?step={left[0].id}">Continue</a>{/if}
		</div>
	</section>
{/if}

<style>
	/* The ticket's paper, so it's plainly the same thing. */
	.setup-card {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 14px 28px;
		padding: 18px 28px;
		color: #2b2522;
		text-shadow: none;
		background: linear-gradient(rgb(239 233 220 / 0.92), rgb(239 233 220 / 0.92)), var(--leak);
		border-radius: 6px;
		box-shadow: 0 10px 26px rgb(0 0 0 / 0.45);
	}
	.punches { display: flex; gap: 8px; }
	svg { width: 30px; fill: none; stroke: rgb(43 37 34 / 0.5); stroke-width: 1.5; }
	svg.done { fill: #2b2522; stroke: none; }
	.text { flex: 1; min-width: 240px; }
	h2 { font-size: 32px; }
	p { font-size: 24px; }
	.row { gap: 10px 20px; }
	.link-btn { align-self: center; padding: 6px 0; font-size: 23px; }
	.btn { background: #2b2522; border-radius: 12px; }
	.setup-card :focus-visible { outline-color: #2b2522; box-shadow: none; }
</style>
