<script>
	// Reviewer pay, for superadmins (backend/api/compensation.go). Each review
	// is worth 4 tickets or 60¢, more in a crunch period; a soft reject 1
	// ticket or 15¢; a hard reject a full review once it's upheld. A
	// reviewer's first 10 reviews are a trial, worth 45 tickets, paid when you
	// pass it here after looking them over. Tickets are paid here (or
	// automatically); contractors, paid in dollars, invoice from their
	// Compensation tab and you mark the invoice paid once the money's sent.
	import { onMount } from 'svelte';
	import { api, get } from '../api.js';
	import { session } from '../session.svelte.js';
	import { date, dayRange, money } from '../format.js';

	let data = $state(null);
	let error = $state('');
	let message = $state('');
	let busy = $state(false);
	let picked = $state({}); // reviewer id → true, for paying tickets
	let open = $state({}); // reviewer id → their trial reviews are shown
	let onlyActive = $state(false); // only reviewers with something to pay or check

	onMount(load);
	async function load() {
		error = '';
		try {
			data = await get('/superadmin/reviewer-pay');
		} catch (e) {
			error = e.message;
		}
	}
	async function run(fn, done) {
		busy = true;
		error = message = '';
		try {
			await fn();
			if (done) message = done;
		} catch (e) {
			error = e.message;
		} finally {
			busy = false;
			await load();
		}
	}

	const me = $derived(session.me?.id);
	const tickets = (n) => `${n.toLocaleString()} ticket${n === 1 ? '' : 's'}`;
	const plural = (n, word) => `${n.toLocaleString()} ${word}${n === 1 ? '' : 's'}`;

	const trials = $derived((data?.reviewers ?? []).filter((r) => !r.trial.passed && r.trial.done >= r.trial.needed));
	const payable = $derived((data?.reviewers ?? []).filter((r) => r.owed_tickets > 0 && r.id !== me));
	const chosen = $derived(payable.filter((r) => picked[r.id]));
	const total = $derived(chosen.reduce((n, r) => n + r.owed_tickets, 0));
	const openInvoices = $derived((data?.invoices ?? []).filter((i) => i.status === 'open'));
	const pastInvoices = $derived((data?.invoices ?? []).filter((i) => i.status !== 'open').slice(0, 30));

	const active = (r) => r.owed_tickets || r.owed_cents || r.invoiced_cents || r.held_for_check || r.held_for_trial || (!r.trial.passed && r.trial.done >= r.trial.needed);
	const shown = $derived((data?.reviewers ?? []).filter((r) => !onlyActive || active(r)));
	const pickAll = () => (picked = Object.fromEntries(payable.map((r) => [r.id, true])));

	function payTickets() {
		const who = chosen.length === 1 ? chosen[0].name : plural(chosen.length, 'reviewer');
		if (!confirm(`Give ${who} ${tickets(total)}? Their reviews are marked paid.`)) return;
		run(async () => {
			await api('POST', '/superadmin/reviewer-pay/tickets', { payments: chosen.map((r) => ({ reviewer_id: r.id, tickets: r.owed_tickets })) });
			picked = {};
		}, `Gave ${who} ${tickets(total)}.`);
	}
	function passTrial(r) {
		const pays = r.trial.applies && !r.trial.paid;
		if (!confirm(`Pass ${r.name}'s trial?${pays ? ` They get ${tickets(r.trial.tickets)} now, and the rest of their reviews can be paid.` : ''}`)) return;
		run(() => api('POST', `/superadmin/reviewer-pay/reviewers/${r.id}/trial`), `${r.name} passed their trial.`);
	}
	function setContractor(r, on, input) {
		const ask = on
			? `Set ${r.name} up as a contractor? They can then choose to be paid in dollars and invoice for their reviews.`
			: `Stop paying ${r.name} in dollars? They go back to tickets. Open invoices stay as they are.`;
		if (!confirm(ask)) {
			input.checked = !on; // put the box back
			return;
		}
		run(() => api('PATCH', `/superadmin/reviewer-pay/reviewers/${r.id}`, { usd_enabled: on }),
			on ? `${r.name} can be paid in dollars now. They pick it on their Compensation tab.` : `${r.name} is paid in tickets again.`);
	}
	function payInvoice(inv) {
		if (!confirm(`Mark ${inv.number} paid? Only do this once you've sent ${inv.reviewer_name} ${money(inv.cents)}: nothing is sent from here.`)) return;
		run(() => api('POST', `/superadmin/review-invoices/${inv.id}/paid`), `${inv.number} is paid.`);
	}
	function cancelInvoice(inv) {
		if (!confirm(`Cancel ${inv.number}? Its reviews go back to unpaid, for ${inv.reviewer_name}'s next invoice.`)) return;
		run(() => api('POST', `/review/compensation/invoices/${inv.id}/cancel`), `${inv.number} is canceled.`);
	}
	function setAuto(on) {
		run(() => api('PATCH', '/superadmin/reviewer-pay/settings', { auto_pay_tickets: on }),
			on ? 'Tickets are paid automatically now, for days that are over.' : 'Tickets are only paid from here now.');
	}

	// ---- Crunch periods ----
	const blank = () => ({ id: null, name: '', starts: '', ends: '', tickets: 5, cents: 75 });
	let crunch = $state(null); // the one being added or edited
	// datetime-local works in the viewer's own time.
	const local = (iso) => {
		const d = new Date(iso);
		return new Date(d.getTime() - d.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
	};
	const edit = (c) => (crunch = { id: c.id, name: c.name, starts: local(c.starts_at), ends: local(c.ends_at), tickets: c.tickets_per_review, cents: c.cents_per_review });
	function saveCrunch(e) {
		e.preventDefault();
		const c = crunch;
		const body = { name: c.name, starts_at: new Date(c.starts).toISOString(), ends_at: new Date(c.ends).toISOString(),
			tickets_per_review: Math.floor(Number(c.tickets)), cents_per_review: Math.round(Number(c.cents)) };
		run(async () => {
			await api(c.id ? 'PATCH' : 'POST', c.id ? `/superadmin/crunch-periods/${c.id}` : '/superadmin/crunch-periods', body);
			crunch = null;
		}, 'Saved. Unpaid reviews in it are worth the new rate.');
	}
	function deleteCrunch(c) {
		if (!confirm(`Delete "${c.name}"? Its unpaid reviews go back to the normal rate.`)) return;
		run(() => api('DELETE', `/superadmin/crunch-periods/${c.id}`), `Deleted "${c.name}".`);
	}
	const when = (t) => new Date(t).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
	const methodLabel = (r) => (r.method === 'usd' ? 'Dollars' : r.asked === 'usd' ? 'Tickets (asked for dollars)' : 'Tickets');
</script>

<div class="stack">
	<p class="small muted">
		A review is worth {data ? `${tickets(data.rates.tickets)} or ${money(data.rates.cents)}` : '4 tickets or 60¢'}, more in a crunch period; a soft reject
		{data ? `${tickets(data.rates.soft_tickets)} or ${money(data.rates.soft_cents)}` : '1 ticket or 15¢'}; a hard reject a full review once it's upheld.
		The first 10 reviews are a trial, paid {tickets(45)} when you pass it. Days run midnight to midnight Eastern.
	</p>
	{#if error}<p class="callout warn toast" role="alert">{error} <button class="link-btn small" onclick={() => (error = '')}>Dismiss</button></p>{/if}
	{#if message && !error}<p class="callout good toast" role="status">{message} <button class="link-btn small" onclick={() => (message = '')}>Dismiss</button></p>{/if}

	{#if data}
		<section class="card flush">
			<!-- Trials waiting -->
			<div class="part">
				<div class="head"><h2>Trials to check</h2><span class="small muted">Look over their first 10 reviews, then pass them.</span></div>
				{#if trials.length}
					<ul class="trials">
						{#each trials as r (r.id)}
							<li>
								<div class="row between">
									<span><b>{r.name}</b> <span class="small muted">{plural(r.reviews, 'review')} so far{r.held_for_trial ? `, ${r.held_for_trial} waiting on this` : ''}</span></span>
									<span class="row">
										<button class="btn small ghost" aria-expanded={!!open[r.id]} onclick={() => (open[r.id] = !open[r.id])}>{open[r.id] ? 'Hide' : 'Their 10 reviews'}</button>
										<button class="btn small primary" disabled={busy || r.id === me} onclick={() => passTrial(r)}>
											Pass{r.trial.applies && !r.trial.paid ? ` and pay ${tickets(r.trial.tickets)}` : ''}
										</button>
									</span>
								</div>
								{#if open[r.id]}
									<ol class="trial-reviews small">
										{#each r.trial_reviews as t}
											<li><a href="/review/{t.submission_id}" target="_blank" rel="noopener">{t.project_name}</a> <span class="muted">· {t.decision} · {date(t.created_at)}</span></li>
										{/each}
									</ol>
								{/if}
							</li>
						{/each}
					</ul>
				{:else}
					<p class="small muted">Nobody's waiting.</p>
				{/if}
			</div>

			<!-- Reviewers -->
			<div class="part">
				<div class="head">
					<h2>Reviewers</h2>
					<label class="check small"><input type="checkbox" bind:checked={onlyActive} /> Only people with something to pay or check</label>
					<label class="check small" title="Every 10 minutes, pay tickets owed for days that are over, and trials that passed. Paid as you; your own wait for someone else.">
						<input type="checkbox" checked={data.auto_pay_tickets} disabled={busy} onchange={(e) => setAuto(e.currentTarget.checked)} />
						Pay tickets automatically
					</label>
				</div>
				<div class="table-wrap">
					<table>
						<thead>
							<tr>
								<th class="pick"><span class="sr-only">Select</span></th>
								<th>Reviewer</th>
								<th>Paid in</th>
								<th title="Set up as a contractor, so they can be paid in dollars">Contractor</th>
								<th class="num">Reviews</th>
								<th title="The first 10 reviews">Trial</th>
								<th class="num" title="Hard rejects waiting for their check, and reviews waiting for the trial">Waiting</th>
								<th class="num">Owed</th>
								<th class="num">Invoiced</th>
								<th class="num">Paid</th>
							</tr>
						</thead>
						<tbody>
							{#each shown as r (r.id)}
								<tr class:chosen={picked[r.id]}>
									<td class="pick">
										{#if r.owed_tickets > 0 && r.id !== me}
											<input type="checkbox" bind:checked={picked[r.id]} aria-label="Pay {r.name} {tickets(r.owed_tickets)}" />
										{/if}
									</td>
									<td><a href="/admin/reviewer-pay/{r.id}" title="See their Compensation tab as they see it">{r.name}</a>{#if r.id === me} <span class="badge" title="You can't pay yourself">You</span>{/if}</td>
									<td class="small">{methodLabel(r)}</td>
									<td><input type="checkbox" checked={r.usd_enabled} disabled={busy || r.id === me} onchange={(e) => setContractor(r, e.currentTarget.checked, e.currentTarget)} aria-label="{r.name} is a contractor" /></td>
									<td class="num">{r.reviews.toLocaleString()}</td>
									<td class="small">
										{#if !r.trial.applies}<span class="muted" title="Some of their first 10 were paid before trials existed">None</span>
										{:else if r.trial.paid}Paid
										{:else if r.trial.passed}<span title="Passed, {tickets(r.trial.tickets)} still to pay">Passed, unpaid</span>
										{:else if r.trial.done >= r.trial.needed}<b>To check</b>
										{:else}{r.trial.done} of {r.trial.needed}{/if}
									</td>
									<td class="num small" class:muted={!r.held_for_check && !r.held_for_trial}>
										{[r.held_for_check && `${r.held_for_check} HQ`, r.held_for_trial && `${r.held_for_trial} trial`].filter(Boolean).join(' · ') || '–'}
									</td>
									<td class="num">
										{#if r.method === 'usd'}{r.owed_cents ? money(r.owed_cents) : '–'}{#if r.owed_tickets} <span class="small muted">+ {tickets(r.owed_tickets)}</span>{/if}
										{:else}{r.owed_tickets ? tickets(r.owed_tickets) : '–'}{/if}
									</td>
									<td class="num">{r.invoiced_cents ? money(r.invoiced_cents) : '–'}</td>
									<td class="num small">{[r.paid_tickets && tickets(r.paid_tickets), r.paid_cents && money(r.paid_cents)].filter(Boolean).join(' + ') || '–'}</td>
								</tr>
							{/each}
						</tbody>
					</table>
				</div>
				<div class="paybar" class:active={chosen.length} aria-live="polite">
					<span>
						{#if chosen.length}<strong>{tickets(total)}</strong> to {plural(chosen.length, 'reviewer')}
						{:else if payable.length}<button class="link-btn" onclick={pickAll}>Select everyone owed tickets</button> ({plural(payable.length, 'reviewer')})
						{:else}<span class="muted">Nobody's owed tickets.</span>{/if}
					</span>
					<button class="btn primary" disabled={busy || !chosen.length} onclick={payTickets}>{busy ? 'Paying…' : chosen.length ? `Pay ${tickets(total)}` : 'Pay tickets'}</button>
				</div>
			</div>

			<!-- Invoices -->
			<div class="part">
				<div class="head"><h2>Invoices</h2><span class="small muted">From contractors. Mark one paid once you've sent the money.</span></div>
				{#if openInvoices.length || pastInvoices.length}
					<div class="table-wrap">
						<table>
							<thead><tr><th>Invoice</th><th>Reviewer</th><th>Days</th><th class="num">Reviews</th><th class="num">Amount</th><th>Status</th><th></th></tr></thead>
							<tbody>
								{#each [...openInvoices, ...pastInvoices] as inv (inv.id)}
									<tr>
										<td><a href="/review/invoices/{inv.id}" target="_blank" rel="noopener">{inv.number}</a></td>
										<td>{inv.reviewer_name}</td>
										<td class="small nowrap">{dayRange(inv.first_day, inv.last_day)}</td>
										<td class="num">{inv.reviews}</td>
										<td class="num">{money(inv.cents)}</td>
										<td><span class="badge {inv.status === 'paid' ? 'good' : inv.status === 'open' ? 'info' : ''}">{inv.status === 'open' ? 'Waiting to be paid' : inv.status === 'paid' ? 'Paid' : 'Canceled'}</span></td>
										<td>
											{#if inv.status === 'open'}
												<span class="row nowrap">
													<button class="btn small primary" disabled={busy || inv.reviewer_id === me} onclick={() => payInvoice(inv)}>Mark paid</button>
													<button class="link-btn small" disabled={busy} onclick={() => cancelInvoice(inv)}>Cancel</button>
												</span>
											{/if}
										</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{:else}
					<p class="small muted">No invoices yet.</p>
				{/if}
			</div>

			<!-- Crunch periods -->
			<div class="part">
				<div class="head">
					<h2>Crunch periods</h2>
					{#if !crunch}<button class="btn small" onclick={() => (crunch = blank())}>Add one</button>{/if}
				</div>
				{#if crunch}
					<form class="crunch-form" onsubmit={saveCrunch}>
						<label>Name <input bind:value={crunch.name} required maxlength="200" placeholder="Launch crunch" /></label>
						<label>Starts <input type="datetime-local" bind:value={crunch.starts} required /></label>
						<label>Ends <input type="datetime-local" bind:value={crunch.ends} required /></label>
						<label>Tickets a review <input type="number" min="1" max="1000" bind:value={crunch.tickets} required /></label>
						<label>Cents a review <input type="number" min="1" max="100000" bind:value={crunch.cents} required /></label>
						<div class="row">
							<button class="btn small primary" disabled={busy}>{crunch.id ? 'Save' : 'Add'}</button>
							<button type="button" class="btn small ghost" onclick={() => (crunch = null)}>Cancel</button>
						</div>
						<p class="small muted full">Times are in your own time zone. Soft rejects stay {tickets(data.rates.soft_tickets)} or {money(data.rates.soft_cents)}.</p>
					</form>
				{/if}
				{#if data.rates.crunches.length}
					<ul class="crunches">
						{#each data.rates.crunches as c (c.id)}
							<li>
								<span><b>{c.name}</b> <span class="small muted">{when(c.starts_at)} to {when(c.ends_at)}</span></span>
								<span class="small">{tickets(c.tickets_per_review)} or {money(c.cents_per_review)} a review</span>
								<span class="row nowrap">
									<button class="link-btn small" onclick={() => edit(c)}>Edit</button>
									<button class="link-btn small" disabled={busy} onclick={() => deleteCrunch(c)}>Delete</button>
								</span>
							</li>
						{/each}
					</ul>
				{:else if !crunch}
					<p class="small muted">None.</p>
				{/if}
			</div>

			<!-- Payments -->
			<div class="part">
				<div class="head"><h2>Payments</h2><span class="small muted">The latest 100.</span></div>
				{#if data.payments.length}
					<div class="table-wrap">
						<table>
							<thead><tr><th>When</th><th>Reviewer</th><th class="num">Reviews</th><th class="num">Paid</th><th>By</th><th>For</th></tr></thead>
							<tbody>
								{#each data.payments as p (p.id)}
									<tr>
										<td class="small">{date(p.created_at)}</td>
										<td>{p.reviewer_name}</td>
										<td class="num">{p.reviews.toLocaleString()}</td>
										<td class="num">{p.currency === 'usd' ? money(p.amount) : tickets(p.amount)}</td>
										<td class="small">{p.paid_by_name || 'Automatic'}</td>
										<td class="small muted">{p.note}</td>
									</tr>
								{/each}
							</tbody>
						</table>
					</div>
				{:else}
					<p class="small muted">Nobody's been paid yet.</p>
				{/if}
			</div>
		</section>
	{/if}
</div>

<style>
	h2 { font-size: 24px; margin: 0; }
	.flush { padding: 0; display: flex; flex-direction: column; }
	.part { display: flex; flex-direction: column; gap: 10px; padding: 16px 18px; }
	.part + .part { border-top: 1px solid var(--line, rgb(255 255 255 / 0.12)); }
	.head { display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: 4px 12px; }
	.between { justify-content: space-between; align-items: center; }
	.nowrap { flex-wrap: nowrap; }
	.num { text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }
	.pick { width: 40px; text-align: center; }
	.sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
	tr.chosen > td { background: var(--deep); }

	.trials { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
	.trials > li { padding: 10px 12px; border-radius: 12px; background: var(--row-bg, var(--deep)); }
	.trial-reviews { margin: 8px 0 0; padding-left: 1.4em; display: grid; gap: 2px; }

	/* Quiet until someone's picked; then it floats, in view while picking more. */
	.paybar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 16px; padding: 10px 14px; border-radius: 14px; }
	.paybar.active { position: sticky; bottom: 12px; z-index: 3; background: var(--navy); box-shadow: 0 4px 18px rgb(0 0 0 / 0.45); }
	/* What just happened, where the eye already is: the bottom of the window. */
	.toast { position: fixed; left: 50%; bottom: 20px; z-index: 20; transform: translateX(-50%); width: min(640px, calc(100vw - 32px)); margin: 0; box-shadow: 0 6px 24px rgb(0 0 0 / 0.45); }
	.toast button { margin-left: 8px; }

	.crunch-form { display: grid; grid-template-columns: repeat(auto-fit, minmax(180px, 1fr)); gap: 10px 14px; align-items: end; }
	.crunch-form label { display: flex; flex-direction: column; gap: 4px; font-size: 0.9rem; }
	.crunch-form .full { grid-column: 1 / -1; margin: 0; }
	.crunches { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; }
	.crunches li { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: 6px 16px; }
	@media (max-width: 640px) { .crunches li { grid-template-columns: minmax(0, 1fr); } }
</style>
