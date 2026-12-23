<script>
	// The review page's Hard reject check tab (HQ and admins): hard rejects
	// waiting for someone to agree with them, make them soft, or put the ship
	// back in the queue. Their owners haven't been told yet. GET
	// /review/hard-rejects, backend/api/hardrejects.go.
	import { get } from '#lib/api.js';
	import { hours, date } from '#lib/format.js';
	import { STAGES, legalName } from '#lib/review.js';
	import HardRejectActions from '#lib/review/HardRejectActions.svelte';
	import LegalName from '#lib/review/LegalName.svelte';

	let items = $state(null);
	let error = $state('');

	async function load() {
		error = '';
		try {
			items = await get('/review/hard-rejects');
		} catch (e) {
			error = e.message;
		}
	}
	load();
</script>

<div class="stack">
	<p class="small muted">
		A reviewer's hard reject waits here until HQ or an admin checks it. Until then nothing happens to the project, and its maker sees it as
		still in review. If an admin has turned it on in the review settings, one nobody checks within 2 days is agreed with
		automatically.
	</p>
	{#if error}<p class="callout warn small" role="alert">{error}</p>{/if}

	{#if items?.length}
		<div class="card flush">
			<ul class="checks">
				{#each items as i (i.submission_id)}
					<li>
						<div class="what">
							<div class="head">
								<a href="/review/{i.submission_id}">{i.project_name}</a>
								<span class="small muted">by <LegalName first={i.owner_first_name} last={i.owner_last_name} />{i.new_seconds ? ` · ${hours(i.new_seconds)} claimed` : ''}<!-- a JOURNAL.md ship claims none --></span>
								{#if !i.held}<span class="badge warn small" title="Made before hard reject checks existed, so it already took effect.">Already in effect</span>{/if}
								{#if i.shipped_again}<span class="badge small">Shipped again since</span>{/if}
							</div>
							<p class="small">
								<span class="muted">{i.reviewer_name || 'Someone'} hard-rejected it at {STAGES[i.stage]?.label.toLowerCase() ?? 'review'}, {date(i.rejected_at)}.</span>
							</p>
							{#if i.reason}<p class="small"><span class="muted">Why (for HQ):</span> {i.reason}</p>{/if}
							{#if i.feedback}<p class="small"><span class="muted">To the maker:</span> {i.feedback}</p>{/if}
						</div>
						<div class="act">
							<HardRejectActions submissionId={i.submission_id} projectName={i.project_name} ownerName={legalName(i.owner_first_name, i.owner_last_name) || undefined} held={i.held} forfeited={i.forfeited_stamps} onchange={load} />
							<a class="btn small ghost" href="/review/{i.submission_id}">Open the ship</a>
						</div>
					</li>
				{/each}
			</ul>
		</div>
	{:else if items}
		<div class="card dashed"><p class="muted">No hard rejects are waiting for a check.</p></div>
	{/if}
</div>

<style>
	.flush { padding: 0; }
	.checks { list-style: none; margin: 0; padding: 0; }
	.checks li {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: 12px 24px;
		padding: 14px 18px;
		border-top: 1px solid var(--line, rgb(255 255 255 / 0.1));
	}
	.checks li:first-child { border-top: 0; }
	@media (max-width: 760px) { .checks li { grid-template-columns: minmax(0, 1fr); } }
	.what { display: flex; flex-direction: column; gap: 4px; min-width: 0; }
	.what p { margin: 0; overflow-wrap: anywhere; }
	.head { display: flex; flex-wrap: wrap; align-items: baseline; gap: 4px 10px; }
	.act { display: flex; flex-direction: column; align-items: flex-start; gap: 8px; }
</style>
