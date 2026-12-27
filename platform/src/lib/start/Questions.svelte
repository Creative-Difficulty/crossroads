<script>
	// The four questions behind a ticket, then signing in. One at a time, each
	// with its own address (?q=2), so the browser's Back goes back a question.
	// Nobody needs an account until the last one.
	import { tick } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { signIn } from '#lib/api.js';
	import { event } from '#lib/analytics.js';
	import { GOAL_HOURS, PROJECT_CATEGORIES, modeLock } from '#lib/format.js';
	import JournalModePicker from '#lib/JournalModePicker.svelte';
	import { PUNCHES } from './punches.js';
	import { firstOpen, save } from './answers.js';

	// onready: they're signed in already, and have answered everything.
	let { answers = $bindable(), q, signedIn, onready, sending = false, error = '' } = $props();

	const cancelled = $derived(page.url.searchParams.get('signin') === 'cancelled');
	const last = $derived(signedIn ? 4 : 5);
	const PACES = [3, 5, 10, 15, 20];
	const CATEGORIES = { ...PROJECT_CATEGORIES, hardware: 'Hardware' };

	// When 60 hours at this pace would be done, and whether that's in time.
	const arrival = $derived.by(() => {
		if (!answers.weekly_hours) return null;
		const at = new Date(Date.now() + (GOAL_HOURS / answers.weekly_hours) * 7 * 86400e3);
		return {
			date: at.toLocaleDateString('en', { month: 'long', day: 'numeric' }),
			late: at >= new Date(2027, 2, 1),
			close: at >= new Date(2027, 1, 1)
		};
	});

	let title = $state();
	let moved = false;
	$effect(() => {
		q;
		if (moved) tick().then(() => title?.focus());
		moved = true;
	});

	$effect(() => save(answers)); // every change, so a reload loses nothing

	const go = (n) => goto(`/start?q=${n}`, { keepFocus: true, noScroll: true });
	function next(e) {
		e.preventDefault();
		event('Ticket Question Answered', { question: q });
		if (q === 4 && signedIn) return onready();
		go(q + 1);
	}
	function skipProject() {
		answers.unsure = true;
		event('Ticket Question Answered', { question: q, unsure: true });
		go(3);
	}
	function leave() {
		answers.signing = true;
		save(answers);
		signIn('/start');
	}
</script>

{#snippet choice(group, value, label)}
	<label class="chip-choice">
		<input type="radio" name={group} {value} bind:group={answers[group]} required={group !== 'category'} />
		<span>{label}</span>
	</label>
{/snippet}

<form class="question" onsubmit={next}>
	{#if q === 1}
		<h1 bind:this={title} tabindex="-1">Where are you headed?</h1>
		<div class="big-choices" role="radiogroup" aria-label="Where are you headed?">
			<label class="big">
				<input type="radio" name="destination" value="trip" bind:group={answers.destination} required />
				<span class="big-title">Across Europe</span>
				<span>Build for {GOAL_HOURS} approved hours, then ride from Berlin with 29 other teens. Trains, food and beds are free.</span>
			</label>
			<label class="big">
				<input type="radio" name="destination" value="shop" bind:group={answers.destination} required />
				<span class="big-title">The prize shop</span>
				<span>Can't travel? Every approved hour still pays 30 tickets to spend on prizes and grants.</span>
			</label>
		</div>
		<p class="hint">You can change your mind later.</p>
	{:else if q === 2}
		<h1 bind:this={title} tabindex="-1">What are you building?</h1>
		<label class="field">
			<span>Give it a name</span>
			<input bind:value={answers.name} oninput={() => (answers.unsure = false)} maxlength="100" required placeholder="My cool project" autocomplete="off" />
		</label>
		<fieldset>
			<legend>What kind of thing is it?</legend>
			<div class="chips">
				{#each Object.entries(CATEGORIES) as [value, label]}{@render choice('category', value, label)}{/each}
			</div>
		</fieldset>
		{#if answers.category === 'hardware'}
			<div class="tracking">
				<h2>How will you track your time?</h2>
				<JournalModePicker bind:mode={answers.journal_mode} />
				{#if answers.journal_mode}<p class="hint">{modeLock(answers.journal_mode)}</p>{/if}
			</div>
		{/if}
		<p class="hint">A rough idea is fine. You can rename it any time.</p>
	{:else if q === 3}
		<h1 bind:this={title} tabindex="-1">How much time have you got?</h1>
		<fieldset>
			<legend class="visually-hidden">Hours a week</legend>
			<div class="chips">
				{#each PACES as h}{@render choice('weekly_hours', h, `${h} hours a week`)}{/each}
			</div>
		</fieldset>
		<p class="readout" aria-live="polite">
			{#if !arrival}
				Pick what you'd really manage in a normal week.
			{:else if answers.destination === 'shop'}
				That's up to {answers.weekly_hours * 30} tickets a week, once your hours are approved.
			{:else if arrival.late}
				{GOAL_HOURS} hours would be done around {arrival.date}. The trip is in February, so you'd need to go faster to make it.
			{:else}
				{GOAL_HOURS} hours would be done around {arrival.date}.{arrival.close ? " The trip is in February, so that's tight." : ''}
			{/if}
		</p>
		{#if answers.destination === 'trip'}
			<p class="hint">The rail pass starts at {GOAL_HOURS} hours and costs a bit more as spots sell, so earlier is easier.</p>
		{/if}
	{:else if q === 4}
		<h1 bind:this={title} tabindex="-1">Pick your punch</h1>
		<p>Pick a punch to finish your card!</p>
		<fieldset>
			<legend class="visually-hidden">Punch shape</legend>
			<div class="shapes">
				{#each Object.entries(PUNCHES) as [value, { label, path }]}
					<label class="shape">
						<input type="radio" name="punch" {value} bind:group={answers.punch} required />
						<svg viewBox="0 0 24 24" aria-hidden="true"><path d={path} /></svg>
						<span>{label}</span>
					</label>
				{/each}
			</div>
		</fieldset>
	{:else}
		<h1 bind:this={title} tabindex="-1">Tickets, please!</h1>
		{#if cancelled}<p class="callout info" role="status">You didn't finish signing in. Your ticket is still here, so try again when you're ready.</p>{/if}
		<p>Sign in with Hack Club to put your name on it. No account yet? You'll make one - don't worry, it's really easy</p>
	{/if}

	{#if error}<p class="callout warn" role="alert">{error}</p>{/if}

	<div class="actions">
		{#if q > 1}<button type="button" class="btn ghost" onclick={() => go(q - 1)}>Back</button>{/if}
		{#if q === 5}
			<button type="button" class="btn go" onclick={leave}>Sign in with Hack Club</button>
		{:else}
			<button class="btn go" disabled={sending || firstOpen(answers) <= q}>
				{q === 4 && signedIn ? (sending ? 'Printing…' : 'Get my ticket') : 'Next'}
			</button>
		{/if}
		{#if q === 2}<button type="button" class="btn unsure" onclick={skipProject}>I don't know yet <span class="skip">skip for now →</span></button>{/if}
		<span class="stops">Stop {q} of {last}</span>
	</div>
</form>

<style>
	.question { display: flex; flex-direction: column; gap: 22px; }
	h1 { font-size: clamp(50px, 4.6vw, 76px); text-wrap: balance; }
	h1:focus-visible { outline: none; box-shadow: none; }
	.stops { margin-left: auto; font-size: 24px; color: var(--muted); font-variant-numeric: tabular-nums; }
	p { max-width: 56ch; font-size: 26px; }
	.hint { font-size: 23px; color: var(--muted); }
	.readout { min-height: 2.6em; }
	fieldset { gap: 10px; }
	legend { font-size: 26px; margin-bottom: 10px; }
	.tracking { display: grid; gap: 14px; }
	.tracking h2 { font-size: 26px; }
	.actions { display: flex; flex-wrap: wrap; align-items: center; gap: 14px 18px; margin-top: 6px; }
	/* Skipping the project: a real button, dashed so it reads as "optional", in the gold of Next. */
	.actions .unsure {
		display: inline-flex; align-items: baseline; gap: 10px;
		padding: 9px 20px; border-radius: 12px;
		color: var(--new); background: rgb(0 0 0 / 0.45);
		box-shadow: none; border: 2px dashed var(--new);
	}
	.actions .unsure .skip { font-size: 0.8em; opacity: 0.85; }
	.actions .unsure:hover { background: rgb(0 0 0 / 0.6); }

	/* The radio itself is hidden; its label is the button. */
	input[type='radio'] { position: absolute; width: 1px; height: 1px; opacity: 0; }
	.big, .chip-choice span, .shape { cursor: pointer; transition: background-color 0.15s, box-shadow 0.15s; }
	.big-choices { display: grid; gap: 14px; }
	.big {
		position: relative;
		display: grid;
		gap: 4px;
		padding: 18px 24px 20px;
		font-size: 24px;
		background: var(--car-bg);
		border-radius: 16px;
		box-shadow: inset 0 0 0 2px var(--navy-edge);
	}
	.big-title { font-size: 36px; line-height: 1.1; }
	.chips { display: flex; flex-wrap: wrap; gap: 10px; }
	.chip-choice { position: relative; }
	.chip-choice span { display: block; padding: 8px 20px; font-size: 26px; background: var(--navy); border-radius: 12px; box-shadow: inset 0 0 0 2px var(--navy-edge); }
	.shapes { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 12px; }
	.shape { position: relative; display: grid; justify-items: center; gap: 4px; padding: 16px 8px 12px; font-size: 23px; background: var(--car-bg); border-radius: 16px; box-shadow: inset 0 0 0 2px var(--navy-edge); }
	.shape svg { width: 46px; fill: #efe9dc; }

	.big:hover, .shape:hover { background: var(--row-hover-bg); }
	.chip-choice:hover span { background: #35405f; }
	/* Picked: the paper of the ticket. */
	.big:has(:checked), .shape:has(:checked), .chip-choice :checked + span { color: #2b2522; background: #efe9dc; box-shadow: none; text-shadow: none; }
	.shape:has(:checked) svg { fill: #2b2522; }
	.big:has(:focus-visible), .shape:has(:focus-visible), .chip-choice :focus-visible + span { outline: 3px solid #fff; outline-offset: 3px; }
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); }
	@media (max-width: 520px) {
		.actions { column-gap: 12px; }
	}
	@media (prefers-reduced-motion: reduce) {
		.big, .chip-choice span, .shape { transition: none; }
	}
</style>
