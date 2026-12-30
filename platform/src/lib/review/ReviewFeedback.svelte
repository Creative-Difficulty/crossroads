<script>
	// The review page's Review feedback tab: what HQ said about your reviews,
	// beside what you wrote. Opening the tab checks them off, which clears its
	// count; the new ones stay marked until you leave. GET /review/feedback,
	// backend/api/reviewfeedback.go.
	import { api, get } from '#lib/api.js';
	import { date } from '#lib/format.js';
	import { refresh } from '#lib/session.svelte.js';

	const OUTCOMES = { final_approval: ['Signed off', 'good'], rejection: ['Rejected', 'info'] };
	let items = $state(null);
	let error = $state('');
	let opened = $state({}); // id → the whole of a long review is showing

	async function load() {
		error = '';
		try {
			items = (await get('/review/feedback')).map((i) => ({ ...i, review: reviewOf(i) }));
		} catch (e) {
			error = e.message;
			return;
		}
		if (items.every((i) => i.seen)) return;
		// If this fails they just stay new until next time.
		try {
			await api('POST', '/review/feedback/seen', { up_to: items[0].id });
			await refresh();
		} catch {}
	}
	load();

	const reviewOf = (i) =>
		[
			['Technical features', i.technical_features],
			['Justification', i.justification],
			['To the maker', i.maker_feedback]
		].filter(([, text]) => text);
	// More than fits in the folded height (.folded).
	const long = (review) => review.reduce((n, [, text]) => n + text.length + 45 * text.split('\n').length, 0) > 600;
</script>

{#if error}
	<div class="callout warn small failed" role="alert">
		<span>Couldn't load your feedback: {error}</span>
		<button class="btn small" onclick={load}>Try again</button>
	</div>
{:else if !items}
	<p class="muted" role="status">Loading your feedback…</p>
{:else if !items.length}
	<div class="card dashed"><p class="muted">No feedback yet. HQ can leave you some when it signs off or rejects a ship you approved.</p></div>
{:else}
	<ul class="card">
		{#each items as i (i.id)}
			{@const [outcome, tone] = OUTCOMES[i.decision] ?? ['Checked', 'info']}
			<li>
				<div class="head">
					<h2>{i.project_name}</h2>
					<span class="badge small {tone}">{outcome}</span>
					{#if !i.seen}<span class="badge small unseen">New</span>{/if}
					<a class="btn small ghost" href="/review/{i.submission_id}" aria-label="Open the review of {i.project_name}">Open the review</a>
				</div>
				<div class="said">
					<p class="words">{i.feedback}</p>
					<p class="small muted">{i.by || 'HQ'}, {date(i.created_at)}</p>
				</div>
				{#if i.review.length}
					<div class="wrote small">
						<h3>What you wrote</h3>
						<dl id="wrote-{i.id}" class:folded={long(i.review) && !opened[i.id]}>
							{#each i.review as [label, text]}
								<div><dt>{label}</dt><dd>{text}</dd></div>
							{/each}
						</dl>
						{#if long(i.review)}
							<button class="link-btn" aria-expanded={!!opened[i.id]} aria-controls="wrote-{i.id}" onclick={() => (opened[i.id] = !opened[i.id])}>
								{opened[i.id] ? 'Show less' : 'Show all of it'}
							</button>
						{/if}
					</div>
				{/if}
			</li>
		{/each}
	</ul>
{/if}

<style>
	ul { display: block; list-style: none; margin: 0; padding: 0 24px; }
	/* HQ's words lead, with the review they're about beside them. */
	li { display: grid; grid-template-columns: minmax(0, 1.2fr) minmax(0, 1fr); gap: 12px 48px; padding: 22px 0 26px; }
	li + li { border-top: 1px solid var(--body); }
	.head { grid-column: 1 / -1; display: flex; flex-wrap: wrap; align-items: center; gap: 6px 10px; }
	.head .btn { margin-left: auto; }
	h2 { margin: 0 4px 0 0; font-size: 26px; line-height: 1.2; overflow-wrap: anywhere; }
	.unseen { background: var(--new); color: #000; text-shadow: none; }
	p, dl, dd, h3 { margin: 0; }
	.words, dd { white-space: pre-wrap; overflow-wrap: anywhere; }
	.said { display: flex; flex-direction: column; gap: 8px; max-width: 68ch; }
	.words { margin-top: -4px; font-size: 27px; line-height: 1.35; }
	h3 { margin-bottom: 6px; font-size: inherit; font-weight: 700; }
	dl { display: flex; flex-direction: column; gap: 10px; }
	dt { color: var(--muted); }
	.folded { max-height: 11em; overflow: hidden; mask-image: linear-gradient(#000 70%, transparent); }
	.wrote .link-btn { margin-top: 6px; }
	.failed { display: flex; flex-direction: row; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 8px 16px; }
	@media (max-width: 860px) {
		ul { padding: 0 16px; }
		li { grid-template-columns: minmax(0, 1fr); gap: 14px; }
		.head .btn { margin-left: 0; }
	}
</style>
