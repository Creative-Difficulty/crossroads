<script>
	// Admin tab: the event date poll's responses (GET /api/admin/event-poll):
	// each voter's email, vote, the hours they've logged, and the hours
	// they've shipped that are approved or still in review. Export CSV
	// downloads the same rows.
	import { onMount } from 'svelte';
	import { get } from '../api.js';
	import { date, hours, slackProfile } from '../format.js';

	let data = $state(null);
	let error = $state('');
	onMount(() => {
		get('/admin/event-poll')
			.then((d) => (data = d))
			.catch((e) => (error = e.message));
	});
	const total = $derived(data?.responses.length ?? 0);
</script>

<div class="stack">
	{#if error}<p class="callout warn small">{error}</p>{/if}
	{#if data}
		<div class="card summary">
			<div>
				<strong>{total.toLocaleString()}</strong> {total === 1 ? 'response' : 'responses'}{#each data.options as o}
					· {o.label}: <strong>{o.votes.toLocaleString()}</strong>{total ? ` (${Math.round((o.votes / total) * 100)}%)` : ''}{/each}
			</div>
			<a class="btn small ghost" href="/api/admin/event-poll?format=csv" download>Export CSV</a>
		</div>
		<div class="card table-wrap">
			<table>
				<thead><tr><th>Name</th><th>Email</th><th>Vote</th><th>Voted</th><th class="num">Logged</th><th class="num">Shipped</th></tr></thead>
				<tbody>
					{#each data.responses as r (r.user_id)}
						<tr>
							<td>{#if r.slack_id}<a href={slackProfile(r.slack_id)} target="_blank" rel="noreferrer">{r.name}</a>{:else}{r.name}{/if}</td>
							<td>{r.email}</td>
							<td>{r.label}</td>
							<td>{date(r.voted_at)}</td>
							<td class="num">{hours(r.logged_seconds)}</td>
							<td class="num">{hours(r.shipped_seconds)}</td>
						</tr>
					{:else}
						<tr><td colspan="6" class="muted">Nobody has voted yet.</td></tr>
					{/each}
				</tbody>
			</table>
		</div>
		<p class="small muted">Logged is the Hackatime time on their linked projects. Shipped is their approved hours plus the hours of ships still in review; rejected ships don't count.</p>
	{:else if !error}
		<p class="muted small">Loading…</p>
	{/if}
</div>

<style>
	.summary { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px; padding: 14px 16px; }
	.num { text-align: right; }
</style>
