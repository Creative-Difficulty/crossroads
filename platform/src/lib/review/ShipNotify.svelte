<script>
	// Being told about new ships (backend/api/offers.go), so nobody has to sit
	// watching an empty queue. A reviewer turns it on for the software queue,
	// the hardware queue or both, and leaves this page open, in a window of
	// its own or behind other things. A new ship is then held for one waiting
	// reviewer at a time, a minute each: this shows it with a countdown, with
	// a desktop notification and a sound if they're looking elsewhere, and
	// they take it or pass.
	//
	// Long polling avoids relying on background timers. A browser can still
	// freeze a tab, so refresh from the server when it becomes visible again.
	import { onMount, onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api.js';
	import { hours, CATEGORY_LABELS } from '#lib/format.js';
	import { session } from '#lib/session.svelte.js';
	import { canDecideStage } from '#lib/review.js';

	// show: whether the settings card belongs on this tab (the offer itself
	// shows on every tab). onchange: the queue isn't what it was.
	let { show = true, onchange = () => {} } = $props();

	// The queues whose first reviews this reviewer can decide.
	const QUEUES = $derived([['review', 'Software'], ['hardware', 'Hardware']].filter(([key]) => canDecideStage(session.me, key)));
	const SOUND_KEY = 'review.notify.sound';

	let status = $state(null);
	let error = $state('');
	let busy = $state(false);
	let answering = $state('');
	let sound = $state(true);
	let permission = $state('default'); // the browser's say on notifications
	// When the offer runs out, on this page's own clock, and what's left of it.
	let deadline = 0;
	let left = $state(0);

	const on = $derived(!!status?.stages.length);
	const offer = $derived(status?.offer ?? null);
	const canNotify = typeof Notification !== 'undefined';

	let closed = false;
	let disconnected = $state(false);
	let request = null; // the one that's open, to drop when the page closes
	let popup = null;
	let ticker = null;
	let audio = null;
	let title = '';

	onMount(() => {
		try {
			sound = localStorage.getItem(SOUND_KEY) !== 'off';
		} catch {
			// The page still works with storage disabled.
		}
		if (canNotify) permission = Notification.permission;
		listen(true);
	});

	onDestroy(() => {
		closed = true;
		request?.abort();
		quiet();
		audio?.close();
	});

	// Takes in what the backend says, and makes a noise about what's new.
	// first: the page just opened, so nothing in it is news.
	function apply(next, first = false) {
		if (closed) return;
		disconnected = false;
		const before = status;
		status = next;
		if (next.offer) {
			deadline = Date.now() + next.offer.seconds_left * 1000;
			tick();
		}
		if (next.offer && next.offer.id !== before?.offer?.id) {
			quiet();
			ticker = setInterval(tick, 250);
			announce(`New ship for you: ${next.offer.project_name}`, `${describe(next.offer)}. Yours for the next ${Math.round(next.offer.seconds_left)} seconds. Open the review page to claim it.`, `offer-${next.offer.id}`);
			if (document.title && !title) title = document.title;
			document.title = `New ship · ${title}`;
		} else if (!next.offer && before?.offer) {
			quiet();
		}
		if (!first && before && !next.reviewing && !next.offer && next.open > before.open && before.open === 0) {
			// Nobody took it, or someone let go of one: it's first come, first served.
			announce(next.open === 1 ? 'A ship is waiting in the queue' : `${next.open} ships are waiting in the queue`, 'Nobody has it yet.', 'open', false);
		}
		if (!first && before && (next.open !== before.open || next.reviewing !== before.reviewing || next.offer?.id !== before.offer?.id)) onchange();
	}

	const describe = (o) => [hours(o.new_seconds), o.stage === 'hardware' ? 'Hardware' : (CATEGORY_LABELS[o.category] ?? null), o.repo_language].filter(Boolean).join(' · ');

	function tick() {
		left = Math.max(0, Math.ceil((deadline - Date.now()) / 1000));
	}

	// Stops everything that was drawing attention to an offer.
	function quiet() {
		clearInterval(ticker);
		ticker = null;
		popup?.close();
		popup = null;
		if (title) document.title = title;
		title = '';
	}

	// A desktop notification if they aren't looking at this page, and a sound.
	function announce(heading, body, tag, isOffer = true) {
		if (sound && isOffer) beep();
		if (!canNotify || Notification.permission !== 'granted') return;
		if (document.visibilityState === 'visible' && document.hasFocus()) return;
		try {
			const n = new Notification(heading, { body, tag: `crossroads-${tag}`, requireInteraction: isOffer });
			n.onclick = () => {
				window.focus();
				n.close();
			};
			if (isOffer) popup = n;
		} catch {
			// Some browsers only allow notifications from a service worker.
		}
	}

	// Two short tones. The browser only lets a page make sound once it's been
	// clicked on, which turning this on does.
	function beep() {
		try {
			audio ??= new (window.AudioContext ?? window.webkitAudioContext)();
			audio.resume?.();
			const at = audio.currentTime;
			for (const [i, freq] of [660, 880].entries()) {
				const osc = audio.createOscillator();
				const gain = audio.createGain();
				osc.frequency.value = freq;
				gain.gain.setValueAtTime(0.0001, at + i * 0.18);
				gain.gain.exponentialRampToValueAtTime(0.2, at + i * 0.18 + 0.02);
				gain.gain.exponentialRampToValueAtTime(0.0001, at + i * 0.18 + 0.16);
				osc.connect(gain).connect(audio.destination);
				osc.start(at + i * 0.18);
				osc.stop(at + i * 0.18 + 0.17);
			}
		} catch {
			// No sound, then.
		}
	}

	// Keeps asking while it's on. One request at a time, each held open by
	// the backend until there's news or 25 seconds pass.
	async function listen(refresh = false) {
		request?.abort();
		if (closed) return;
		request = new AbortController();
		const { signal } = request;
		while (!signal.aborted && (refresh || status?.stages.length)) {
			try {
				const query = refresh ? '' : `?wait=25&since=${encodeURIComponent(status.token)}`;
				const res = await fetch('/api/review/notify' + query, { signal, cache: 'no-store' });
				if (!res.ok) throw new Error(`${res.status}`);
				const next = await res.json();
				if (signal.aborted) return;
				apply(next, !status);
				refresh = false;
			} catch {
				if (signal.aborted) return;
				disconnected = true;
				refresh = true;
				await new Promise((r) => setTimeout(r, 3000));
			}
		}
	}

	function resume() {
		if (closed || busy || document.visibilityState !== 'visible') return;
		if (canNotify) permission = Notification.permission;
		if (offer) tick();
		listen(true);
	}

	async function save(stages, dm) {
		error = '';
		busy = true;
		// Asked for here, while the browser still counts this as their click.
		if (stages.length && canNotify && Notification.permission === 'default') {
			Notification.requestPermission().then((p) => (permission = p)).catch(() => {});
		}
		// A first beep, so they know what to listen for (and the browser lets later ones through).
		if (!on && stages.length && sound) beep();
		try {
			request?.abort(); // it's waiting on the old answer
			apply(await api('PUT', '/review/notify', { stages, dm }), true);
			onchange();
		} catch (e) {
			error = e.message;
		} finally {
			busy = false;
			listen(!!error);
		}
	}
	const toggleQueue = (key) => save(status.stages.includes(key) ? status.stages.filter((s) => s !== key) : [...status.stages, key], status.dm);

	function setSound(wanted) {
		sound = wanted;
		try {
			localStorage.setItem(SOUND_KEY, wanted ? 'on' : 'off');
		} catch {
			// Keep the setting for this visit.
		}
		if (wanted) beep();
	}

	// Opening a link or notification must never accept an offer.
	async function take(id) {
		if (busy) return;
		answering = 'accept';
		error = '';
		busy = true;
		try {
			const res = await api('POST', `/review/offers/${id}/accept`);
			quiet();
			await goto(`/review/${res.submission_id}`);
		} catch (e) {
			error = e.message;
		} finally {
			answering = '';
			busy = false;
		}
	}

	async function pass() {
		answering = 'pass';
		error = '';
		busy = true;
		try {
			await api('POST', `/review/offers/${offer.id}/pass`);
		} catch (e) {
			error = e.message;
		} finally {
			answering = '';
			busy = false;
			listen(true);
		}
	}
</script>

<svelte:document onvisibilitychange={resume} />
<svelte:window ononline={resume} />

{#if error}<p class="callout warn small notice" role="alert">{error}</p>{/if}

{#if offer}
	<section class="offer" aria-labelledby="offered-project">
		<div class="project">
			<div role="alert" aria-atomic="true">
				<span class="small held">Held for you</span>
				<h2 id="offered-project">{offer.project_name}</h2>
			</div>
			<p class="small muted">{describe(offer)}</p>
		</div>
		<div class="clock">
			{#if left > 0}
				<span class="count" role="timer" aria-live="off" aria-label={`${left} seconds left to claim`}>
					{Math.floor(left / 60)}:{String(left % 60).padStart(2, '0')}
				</span>
				<span class="small muted">left to claim</span>
			{:else}
				<span role="status">Time’s up</span>
			{/if}
		</div>
		<div class="actions">
			<button class="btn primary" disabled={busy || left === 0} onclick={() => take(offer.id)}>
				{answering === 'accept' ? 'Claiming…' : 'Review it'}
			</button>
			<button class="btn ghost" aria-describedby="pass-note" disabled={busy || left === 0} onclick={pass}>
				{answering === 'pass' ? 'Passing…' : 'Pass'}
			</button>
			<span class="small muted" id="pass-note">Pass skips this ship for 3 hours.</span>
		</div>
	</section>
{:else if show && status}
	<section class="card notify" aria-labelledby="notify-head">
		<div class="setting">
			<div class="summary">
				<h2 id="notify-head">New ship alerts</h2>
				<p class="small muted" role="status">
					{#if disconnected}
						Reconnecting. You may miss offers while offline.
					{:else if status.lapsed}
						Alerts paused after two missed offers. Choose a queue to start again.
					{:else if !on}
						Choose a queue to get {status.offer_seconds} seconds to claim a new ship.
					{:else if status.reviewing}
						Offers are paused until you finish or release your claim.
					{:else if status.open > 0}
						{status.open === 1 ? 'One ship is available.' : `${status.open} ships are available.`} Offers resume when your queue is empty.
					{:else}
						Waiting for a ship. Keep this tab open.
					{/if}
				</p>
			</div>
			<div class="queues" role="group" aria-label="Queues for new ship alerts">
				{#each QUEUES as [key, label]}
					<label class="check queue">
						<input type="checkbox" checked={status.stages.includes(key)} disabled={busy} onchange={() => toggleQueue(key)} />
						{label}
					</label>
				{/each}
			</div>
		</div>
		{#if on}
			<div class="options small">
				<label class="check"><input type="checkbox" checked={sound} onchange={(e) => setSound(e.currentTarget.checked)} /> Sound</label>
				{#if status.can_dm}
					<label class="check"><input type="checkbox" checked={status.dm} disabled={busy} onchange={(e) => save(status.stages, e.currentTarget.checked)} /> Slack DM</label>
				{/if}
				{#if !canNotify}
					<span class="muted">Desktop notifications aren’t available in this browser.</span>
				{:else if permission === 'denied'}
					<span class="muted">Desktop notifications are blocked in site settings.</span>
				{:else if permission === 'default'}
					<button class="link-btn" onclick={() => Notification.requestPermission().then((p) => (permission = p))}>Allow desktop notifications</button>
				{:else}
					<span class="muted">Desktop notifications on</span>
				{/if}
				<details>
					<summary>How offers work</summary>
					<p class="muted measure">The reviewer who’s waited longest gets {status.offer_seconds} seconds to claim a ship. If they pass or miss it, the next person gets a turn. Two missed offers in a row pause alerts. Your browser may also put this tab to sleep.</p>
				</details>
			</div>
		{/if}
	</section>
{/if}
{#if disconnected && (offer || (show && !status))}
	<p class="callout warn small notice" role="status">Reconnecting to new ship alerts. You may miss offers while offline.</p>
{/if}

<style>
	.offer, .notify, .notice { margin-bottom: var(--gap); }
	.notify { gap: 12px; }
	.setting { display: flex; align-items: center; justify-content: space-between; gap: 12px 24px; }
	.summary { display: grid; gap: 4px; }
	.summary h2 { font-size: 30px; }
	.summary p { max-width: 64ch; text-wrap: pretty; }
	.queues { display: flex; flex-wrap: wrap; gap: 8px; flex-shrink: 0; }
	.queue {
		min-height: 44px;
		padding: 6px 14px;
		background: var(--deepest);
		border: 1px solid var(--head);
		border-radius: 12px;
	}
	.queue:has(:checked) { background: var(--navy-deep); border-color: var(--info); }
	.queue:hover { border-color: var(--text); }
	.notify input { accent-color: var(--info); }
	.options {
		display: flex;
		align-items: baseline;
		flex-wrap: wrap;
		gap: 4px 24px;
		padding-top: 8px;
		border-top: 1px solid var(--body);
	}
	.options .check, .options .link-btn, summary { min-height: 36px; }
	.options .link-btn { align-self: auto; }
	summary { cursor: pointer; line-height: 36px; }
	details { margin-left: auto; }
	details[open] { flex-basis: 100%; }
	details p { padding-top: 4px; }
	.offer {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto auto;
		align-items: center;
		gap: 12px 32px;
		background: var(--navy-deep);
		border: 2px solid var(--navy-edge);
		border-radius: var(--radius);
		padding: 18px 24px;
	}
	.project { min-width: 0; overflow-wrap: anywhere; }
	.held { color: var(--info); }
	.project h2 { font-size: 36px; margin: 2px 0 4px; }
	.clock { display: grid; justify-items: center; }
	.count { font-variant-numeric: tabular-nums; font-size: 48px; line-height: 1; }
	.actions { display: grid; grid-template-columns: auto auto; gap: 6px 12px; align-items: center; }
	.actions .primary:not(:disabled) { color: var(--ink); text-shadow: none; background: var(--light); }
	.actions .ghost { border-radius: 12px; }
	.actions span { grid-column: 1 / -1; text-align: center; }
	@media (min-height: 540px) {
		.offer { position: sticky; top: 8px; z-index: 2; }
	}
	@media (max-width: 760px) {
		.setting { align-items: stretch; flex-direction: column; }
		.queue { flex: 1; justify-content: center; }
		.options { gap: 4px 16px; }
		details { margin-left: 0; }
		.notify, .offer { padding: 16px; }
		.offer { grid-template-columns: minmax(0, 1fr) auto; column-gap: 12px; }
		.project h2 { font-size: 30px; }
		.count { font-size: 40px; }
		.actions { grid-column: 1 / -1; }
		.actions .btn { padding-inline: 12px; }
	}
</style>
