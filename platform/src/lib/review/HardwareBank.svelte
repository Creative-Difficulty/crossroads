<script>
	// The hardware bank, at the top of the hardware queue (Figma: "bank").
	// Each hardware review puts a ticket in the jar, a soft reject half of one.
	// It counts down to the bank's end (Friday midnight, Eastern); if the
	// hardware queue goes under the line (5) first, the countdown turns into
	// Claim, which puts what's in the jar onto the reviewer's tickets, and the
	// jar fades away. From GET /review/hardware-bank; see
	// backend/api/hardwarebank.go.
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.js';
	import { refresh } from '#lib/session.svelte.js';
	import jar from '../assets/bank/jar.webp';
	import coin from '../assets/bank/coin.webp';

	let bank = $state(null);
	let now = $state(Date.now());
	let busy = $state(false);
	let error = $state('');
	// After a claim: the tickets it gave, shown while the jar fades.
	let paid = $state(0);
	let gone = $state(false);

	async function load() {
		try {
			bank = (await get('/review/hardware-bank')).bank;
		} catch {
			// The queue works without it; try again next time.
		}
	}

	onMount(() => {
		load();
		// Each second for the countdown; each minute for the queue, which
		// other reviewers are bringing down too.
		const tick = setInterval(() => (now = Date.now()), 1000);
		const poll = setInterval(() => !busy && !paid && load(), 60_000);
		return () => {
			clearInterval(tick);
			clearInterval(poll);
		};
	});

	const left = $derived(bank ? Math.max(0, new Date(bank.ends_at) - now) : 0);
	// When the time runs out, ask again: a locked bank is gone, an unlocked
	// one stays to be claimed.
	let reloadedFor = '';
	$effect(() => {
		if (bank && left === 0 && reloadedFor !== bank.ends_at) {
			reloadedFor = bank.ends_at;
			load();
		}
	});

	// "36 hours left"; "4 days, 9 hours left" past two days; minutes in the
	// last hour.
	const plural = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;
	function countdown(ms) {
		const m = Math.ceil(ms / 60000);
		const h = Math.floor(m / 60);
		if (h >= 48) return `${plural(Math.floor(h / 24), 'day')}${h % 24 ? `, ${plural(h % 24, 'hour')}` : ''} left`;
		if (h >= 1) return `${plural(h, 'hour')} left`;
		return `${plural(m, 'minute')} left`;
	}
	const tickets = (n) => plural(n, 'ticket');

	const canClaim = $derived(bank?.unlocked && !bank.claimed && bank.payout > 0 && bank.trial_passed);
	const shown = $derived(!!bank && !gone && (!bank.claimed || paid > 0));

	// The coins in the jar: one per ticket (a half counts), so each review
	// adds one, in the Figma's places from the bottom up (the first lie under
	// the later), then on up to the neck. Past that the jar stays full.
	const PLACES = [
		[34, 123, 0], [74, 126, 0], [97, 115, 0], [74, 106, 0], [97, 95, 0], [32, 89, 0], [54, 84, 14],
		[79.15, 69.15, -33.69], [98.15, 61.15, -33.69], [32.46, 59.46, -67.38],
		[56, 48, 20], [92, 40, -15], [36, 38, 55], [64, 34, -40]
	];
	const coins = $derived(bank ? PLACES.slice(0, Math.min(PLACES.length, Math.ceil(bank.tickets))) : []);

	// Only coins they haven't seen yet drop in, so coming back from a review
	// they watch theirs land. Remembered per bank on this device.
	const SEEN = 'crossroads.hardware-bank-coins';
	let seen = $state(null); // how many coins were in the jar last time
	$effect(() => {
		if (!bank || seen !== null) return;
		try {
			seen = JSON.parse(localStorage.getItem(SEEN))?.[bank.id] ?? 0;
		} catch {
			seen = 0;
		}
	});
	$effect(() => {
		if (!bank || seen === null) return;
		try {
			localStorage.setItem(SEEN, JSON.stringify({ [bank.id]: coins.length }));
		} catch {
			// Without storage, every coin drops each time: no harm.
		}
	});

	async function claim() {
		busy = true;
		error = '';
		try {
			const got = await api('POST', '/review/hardware-bank/claim');
			paid = got.bank.claimed.tickets;
			bank = got.bank;
			refresh();
			// Let them see it, then the jar fades (see .claimed) and it's gone.
			setTimeout(() => (gone = true), 2600);
		} catch (e) {
			error = e.message;
			load();
		} finally {
			busy = false;
		}
	}
</script>

{#if shown}
	<section class="bank" class:claimed={paid > 0} aria-label="Hardware bank" aria-live="polite">
		{#if paid}
			<p class="top paid">+{tickets(paid)}</p>
		{:else if canClaim}
			<button class="top claim" disabled={busy} onclick={claim} data-track="hardware-bank.claim">{busy ? 'Claiming…' : 'Claim'}</button>
		{:else if bank.unlocked}
			<p class="top">Unlocked</p>
		{:else}
			<p class="top"><time datetime={bank.ends_at} title={new Date(bank.ends_at).toLocaleString()}>{countdown(left)}</time></p>
		{/if}

		<div class="jar" aria-hidden="true">
			{#if seen !== null}
				{#each coins as [x, y, turn], i (i)}
					<img class="coin" class:new={i >= seen} src={coin} alt="" width="68" height="68" style:left="{x}px" style:top="{y}px" style:--turn="{turn}deg" style:--i={i} style:--d={Math.max(0, i - seen)} />
				{/each}
			{/if}
			<img class="glass" src={jar} alt="" width="186" height="206" />
		</div>

		<p class="amount">{paid ? 'Added to your tickets' : `${tickets(bank.tickets)} in the bank`}</p>
		{#if !paid}
			<p class="rules">
				{#if canClaim}
					The hardware queue is under {bank.unlock_below}. Claim your tickets.
				{:else if bank.unlocked && bank.payout > 0}
					Yours to claim once an admin checks your trial reviews.
				{:else if bank.unlocked}
					The queue's under {bank.unlock_below}: hardware reviews still fill the bank until the time runs out.
				{:else}
					Get the hardware queue below {bank.unlock_below} to claim (it's at {bank.queue}).
				{/if}
				<br />Each hardware review adds 1 ticket to the bank, a soft reject ½.
			</p>
		{/if}
		{#if error}<p class="error" role="alert">{error}</p>{/if}
	</section>
{/if}

<style>
	/* A column of its own at the top of the hardware queue, as in the Figma:
	   the countdown (or Claim) over the jar, then what's in it. */
	.bank {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 4px;
		margin: 0 auto 8px;
		max-width: 360px;
		text-align: center;
		font-family: 'Crimson Pro', Georgia, serif;
		color: var(--text);
	}
	p { margin: 0; }
	.top { font-size: 24px; line-height: 1.2; color: var(--warn); font-variant-numeric: tabular-nums; }
	.claim {
		padding: 0 18px;
		font: inherit;
		font-size: 26px;
		line-height: 1.3;
		color: var(--warn);
		background: color-mix(in srgb, var(--warn) 12%, transparent);
		border: 0;
		border-radius: 999px;
		box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--warn) 60%, transparent);
		cursor: pointer;
		animation: beckon 1.6s ease-in-out infinite;
	}
	.claim:hover { background: color-mix(in srgb, var(--warn) 22%, transparent); }
	.claim:focus-visible { outline: 2px solid var(--warn); outline-offset: 3px; }
	.claim:disabled { cursor: progress; animation: none; opacity: 0.7; }
	@keyframes beckon { 50% { box-shadow: inset 0 0 0 1px var(--warn), 0 0 14px color-mix(in srgb, var(--warn) 45%, transparent); } }

	/* The jar over its coins; new ones drop in one after another. */
	.jar { position: relative; width: 186px; height: 206px; flex: none; margin-top: -8px; }
	/* Stretched wider and shorter than the photo, as in the Figma. */
	.glass { position: absolute; inset: 0; width: 186px; height: 206px; opacity: 0.8; pointer-events: none; }
	.coin {
		position: absolute;
		width: 68px;
		height: 68px;
		transform: rotate(var(--turn));
	}
	.coin.new { animation: drop 0.6s cubic-bezier(0.3, 1.25, 0.5, 1) backwards; animation-delay: calc(0.3s + var(--d) * 120ms); }
	@keyframes drop { from { transform: translateY(-150px) rotate(calc(var(--turn) + 90deg)); opacity: 0; } }

	.amount { font-size: 20px; line-height: 1.2; font-variant-numeric: tabular-nums; }
	.rules { font-size: 17px; line-height: 1.3; color: var(--muted); text-wrap: balance; }
	.error { font-size: 17px; color: var(--warn); }

	/* Claimed: a moment to see it, then the whole jar fades away. */
	.claimed { animation: fade 0.9s ease-in 1.7s forwards; }
	.claimed .coin { animation: lift 0.7s ease-in forwards; animation-delay: calc(var(--i) * 50ms); }
	@keyframes lift { to { transform: translateY(-60px) rotate(var(--turn)); opacity: 0; } }
	@keyframes fade { to { opacity: 0; transform: translateY(-8px); } }

	@media (prefers-reduced-motion: reduce) {
		.coin, .coin.new, .claimed .coin, .claim { animation: none; }
		.claimed { animation: fade 0.01s linear 1.7s forwards; }
	}
</style>
