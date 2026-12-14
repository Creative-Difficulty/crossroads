<script>
	// The Orders tab's grants (Fulfilment.svelte), sent as HCB card grants
	// (backend/api/hcbgrants.go): grants to check, the grant order queue, the
	// grants sent, and the HCB connection and automatic sending.
	import { onMount } from 'svelte';
	import Orders from './Orders.svelte';
	import { page } from '$app/state';
	import { api, get } from '../api.js';
	import { date, money } from '../format.js';
	import { isSuperadmin } from '../session.svelte.js';

	let data = $state(null);
	let caps = $state({ grant: '', day: '' });
	let msg = $state(null);
	let busy = $state(false);
	let ids = $state({}); // grant id → the cdg_ ID typed in for it
	let matches = $state({}); // grant id → HCB's card grants that could be it

	async function load() {
		try {
			data = await get('/admin/hcb');
			caps = { grant: data.max_auto_grant_cents / 100, day: data.max_auto_day_cents / 100 };
		} catch (e) {
			msg = { tone: 'warn', text: e.message };
		}
	}
	// Back from HCB after connecting: the backend sends a code, never text,
	// so a link can't put words on this page.
	const RESULTS = {
		connected: { tone: 'good', text: 'HCB is connected.' },
		'not-superadmin': { tone: 'warn', text: 'Only superadmins can connect HCB.' },
		off: { tone: 'warn', text: "HCB isn't set up on this server." },
		expired: { tone: 'warn', text: 'That took too long, or was started in another browser. Try connecting again.' },
		denied: { tone: 'warn', text: 'HCB access was denied, so nothing changed.' },
		'exchange-failed': { tone: 'warn', text: "HCB didn't accept the sign-in. Try again; the server log says why." }
	};
	onMount(() => {
		msg = RESULTS[page.url.searchParams.get('hcb')] ?? null;
		load();
	});

	async function run(fn, good) {
		msg = null;
		busy = true;
		try {
			await fn();
			if (good) msg = { tone: 'good', text: good };
		} catch (e) {
			msg = { tone: 'warn', text: e.message };
		} finally {
			busy = false;
			await load();
		}
	}

	function setAuto(on) {
		if (on && !confirm(`Send grants automatically? Grant orders go out as HCB card grants once they're ${data.hold_hours} hours old, as you, up to ${money(data.max_auto_grant_cents)} a grant and ${money(data.max_auto_day_cents)} a day. Anything bigger waits in Grant orders for someone to send it.\n\nFirst make sure no pending grant order was already sent on HCB by hand, or it'll be sent again.`)) {
			load();
			return;
		}
		run(() => api('PATCH', '/admin/hcb/settings', { auto_send: on }), on ? 'Grants are sent automatically now.' : 'Grants are only sent by hand now.');
	}
	function saveCaps(e) {
		e.preventDefault();
		run(
			() => api('PATCH', '/admin/hcb/settings', { max_auto_grant_cents: Math.round(Number(caps.grant) * 100), max_auto_day_cents: Math.round(Number(caps.day) * 100) }),
			'Saved the caps.'
		);
	}
	function disconnect() {
		if (!confirm('Disconnect HCB? Crossroads forgets its access and automatic sending goes off. To be sure, revoke Crossroads in your HCB settings too.')) return;
		run(() => api('DELETE', '/admin/hcb/connection'), 'HCB is disconnected.');
	}

	async function findMatches(g) {
		msg = null;
		try {
			matches[g.id] = await get(`/admin/hcb/grants/${g.id}/matches`);
		} catch (e) {
			msg = { tone: 'warn', text: e.message };
		}
	}
	async function settle(g, status, hcbID) {
		const text =
			status === 'sent'
				? `Mark grant #${g.id} sent as ${hcbID}? Its orders are fulfilled.`
				: `Mark grant #${g.id} as never made? Its orders go back in Grant orders, to be sent by hand. Only do this if you checked HCB and there's no ${money(g.amount_cents)} grant to ${g.email}.`;
		if (!confirm(text)) return;
		msg = null;
		busy = true;
		try {
			await api('POST', `/admin/hcb/grants/${g.id}/resolve`, { status, hcb_id: hcbID });
			msg = { tone: 'good', text: `Grant #${g.id} settled.` };
		} catch (e) {
			// HCB's list didn't agree. A superadmin who has looked on HCB
			// themselves can settle it anyway.
			if (isSuperadmin() && e.message.includes('superadmin can settle it anyway') && confirm(`${e.message}\n\nSettle it anyway? Only if you've checked on HCB yourself.`)) {
				try {
					await api('POST', `/admin/hcb/grants/${g.id}/resolve`, { status, hcb_id: hcbID, force: true });
					msg = { tone: 'good', text: `Grant #${g.id} settled.` };
				} catch (e2) {
					msg = { tone: 'warn', text: e2.message };
				}
			} else {
				msg = { tone: 'warn', text: e.message };
			}
		} finally {
			busy = false;
			await load();
		}
	}

	const toCheck = $derived(data?.grants.filter((g) => g.needs_checking) ?? []);
</script>

<div class="stack">
	{#if msg}<p class="callout {msg.tone} small">{msg.text}</p>{/if}
	{#if data}
		<p class="small muted">
			Grants go out as HCB card grants from <strong>{data.org}</strong>: one person's pending orders of one grant item make one card
			grant, with that item's settings from the Shop items tab. HCB takes the money out of the org and emails the person straight away;
			they make the card themselves.
		</p>
		{#if !data.available}
			<p class="callout warn small">HCB isn't set up on this server, so grants can only be marked fulfilled by hand. Only the real site talks to HCB, with HCB_CLIENT_ID and HCB_CLIENT_SECRET set: HCB has no test mode, so every grant is real money.</p>
		{:else if !data.connected}
			<p class="callout warn small">HCB isn't connected, so grants can't be sent from here yet. {isSuperadmin() ? 'Connect it under HCB, below.' : 'A superadmin connects it.'}</p>
		{:else if data.auto_send && !isSuperadmin()}
			<p class="small">Grants are being sent automatically once they're {data.hold_hours} hours old, up to {money(data.max_auto_grant_cents)} a grant. Don't send them on HCB by hand.</p>
		{/if}

		{#if toCheck.length}
			<section class="card stack">
				<div class="card-title"><h2>To check</h2></div>
				<p class="small muted">
					Crossroads couldn't tell whether HCB made these. Look on HCB for a card grant to that email for that amount. Their orders stay
					pending, and can't be sent again or cancelled, until you say which.
				</p>
				{#each toCheck as g (g.id)}
					<div class="check-grant stack-sm">
						<div><strong>#{g.id}</strong> · {money(g.amount_cents)} to {g.email} ({g.user.name}) · {g.item_name} · orders {g.order_ids.join(', ')} · {date(g.created_at)}</div>
						{#if g.error}<div class="small muted">{g.error}</div>{/if}
						<div class="row">
							<button class="btn small ghost" disabled={busy} onclick={() => findMatches(g)}>Look on HCB</button>
							<input class="small" placeholder="cdg_… or its link" bind:value={ids[g.id]} style="max-width: 220px" />
							<button class="btn small" disabled={busy || !ids[g.id]} onclick={() => settle(g, 'sent', ids[g.id])}>It was sent</button>
							<button class="btn small ghost" disabled={busy} onclick={() => settle(g, 'failed')}>It wasn't made</button>
						</div>
						{#if matches[g.id]}
							{#if matches[g.id].length}
								<div class="small">
									HCB has {matches[g.id].length} card grant{matches[g.id].length > 1 ? 's' : ''} for {money(g.amount_cents)} to {g.email} that {matches[g.id].length > 1 ? "aren't" : "isn't"} on any other Crossroads grant:
									{#each matches[g.id] as m}
										<div class="row">
											<code>{m.id}</code> {m.status}{m.created_at ? ` · ${date(m.created_at)}` : ''}
											<button class="btn small" disabled={busy} onclick={() => settle(g, 'sent', m.id)}>That's it</button>
										</div>
									{/each}
								</div>
							{:else}
								<p class="small">HCB's list shows no other card grant for {money(g.amount_cents)} to {g.email}. Check the org's card grants on HCB too before saying it wasn't made: the list may not go back far enough.</p>
							{/if}
						{/if}
					</div>
				{/each}
			</section>
		{/if}

		<section class="stack">
			<h2>Grant orders</h2>
			<Orders grants onchange={load} />
		</section>

		<section class="card stack">
			<div class="card-title"><h2>Sent through HCB</h2></div>
			{#if data.grants.length}
				<div class="table-wrap">
					<table>
						<thead><tr><th>#</th><th>Who</th><th>Item</th><th>Amount</th><th>Status</th><th>Orders</th><th>Sent</th></tr></thead>
						<tbody>
							{#each data.grants as g (g.id)}
								<tr>
									<td class="small">{g.id}</td>
									<td class="small">{g.user.name}<br /><span class="muted">{g.email}</span></td>
									<td class="small">{g.item_name}</td>
									<td>{money(g.amount_cents)}</td>
									<td class="small">
										{g.hcb_id ?? ''}
										{#if g.status !== 'sent'}<div class="muted">{g.status}{g.error ? `: ${g.error}` : ''}</div>{/if}
									</td>
									<td class="small">{g.order_ids?.join(', ') || '–'}</td>
									<td class="small">{date(g.created_at)}{g.automatic ? ' · automatic' : ''}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
			{:else}
				<p class="muted small">No grants sent through HCB yet.</p>
			{/if}
		</section>

		<!-- The HCB connection and automatic sending are superadmins' to change,
		     so only they see them. Admins send and settle grants above. -->
		{#if isSuperadmin()}
		<div class="settings">
			<section class="card stack">
				<div class="card-title"><h2>HCB</h2></div>
				{#if !data.available}
					<p class="small muted">Not set up on this server.</p>
				{:else if data.connected}
					<p class="small">Connected{#if data.hcb_user_name} as <strong>{data.hcb_user_name}</strong>{/if}{data.connected_by_name ? `, by ${data.connected_by_name}` : ''}{data.connected_at ? ` on ${date(data.connected_at)}` : ''}. Grants show on HCB as sent by them.</p>
					{#if isSuperadmin()}
						<div class="row">
							<a class="btn small ghost" href="/api/admin/hcb/connect" data-sveltekit-reload onclick={(e) => { if (!confirm(`Reconnect HCB? Its access is replaced by the HCB account you approve with, and the current one is revoked.`)) e.preventDefault(); }}>Reconnect</a>
							<button class="btn small ghost" disabled={busy} onclick={disconnect}>Disconnect</button>
						</div>
					{/if}
				{:else}
					<p class="small">Not connected. A manager of {data.org} on HCB approves Crossroads once; grants are then sent as them.</p>
					{#if isSuperadmin()}
						<div><a class="btn small primary" href="/api/admin/hcb/connect" data-sveltekit-reload>Connect HCB</a></div>
					{:else}
						<p class="small muted">A superadmin connects it.</p>
					{/if}
				{/if}
			</section>

			{#if data.available}
				<section class="card stack">
					<div class="card-title"><h2>Automatic sending</h2></div>
					<p class="small muted">
						When it's on, every 10 minutes Crossroads sends grant orders that are at least {data.hold_hours} hours old, as whoever switched it
						on. Grants over the cap per grant, past the cap per day, to whoever switched it on, or that failed once wait in Grant orders. If
						anything goes wrong it switches itself off.
					</p>
					{#if data.auto_send_stopped && !data.auto_send}
						<p class="callout warn small">It switched itself off: {data.auto_send_stopped}</p>
					{/if}
					<label class="check">
						<input type="checkbox" checked={data.auto_send} disabled={busy || !isSuperadmin() || (!data.connected && !data.auto_send)} onchange={(e) => setAuto(e.currentTarget.checked)} />
						Send grants automatically{data.auto_send && data.auto_send_by_name ? `, as ${data.auto_send_by_name}` : ''}
					</label>
					<p class="small">Sent automatically in the last 24 hours: {money(data.auto_sent_cents_24h)} of {money(data.max_auto_day_cents)}.</p>
					<form class="row" onsubmit={saveCaps}>
						<label class="field"><span>Cap per grant ($)</span><input type="number" min="1" step="0.01" required disabled={!isSuperadmin()} bind:value={caps.grant} /></label>
						<label class="field"><span>Cap per day ($)</span><input type="number" min="1" step="0.01" required disabled={!isSuperadmin()} bind:value={caps.day} /></label>
						{#if isSuperadmin()}<button class="btn small" disabled={busy}>Save caps</button>{/if}
					</form>
				</section>
			{/if}
		</div>
		{/if}
	{/if}
</div>

<style>
	.check-grant { padding: 10px 0; border-top: 1px solid var(--rule); }
	.check-grant:first-of-type { border-top: 0; }
	form.row { align-items: flex-end; flex-wrap: wrap; gap: 12px; }
	form.row .field { max-width: 180px; }
	.settings { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 26em), 1fr)); gap: 16px; align-items: start; }
</style>
