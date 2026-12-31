<script>
	// The review queues: software and hardware ships waiting for a reviewer,
	// and ships waiting for the fraud check and for HQ sign-off. See
	// backend/api/stages.go for the rules.
	import { untrack } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, get, peek } from '#lib/api.js';
	import { session, refresh } from '#lib/session.svelte.js';
	import { hours, date, CATEGORY_LABELS } from '#lib/format.js';
	import { STAGES, canDecideStage, canManageRejections, canPrereview, reasonLabel, time, legalName } from '#lib/review.js';
	import LegalName from '#lib/review/LegalName.svelte';
	import ReviewDashboard from '#lib/review/ReviewDashboard.svelte';
	import ReviewBonuses from '#lib/review/ReviewBonuses.svelte';
	import DerbyTagline from '#lib/review/DerbyTagline.svelte';
	import ShipNotify from '#lib/review/ShipNotify.svelte';
	import PastReviews from '#lib/review/PastReviews.svelte';
	import Prereviews from '#lib/review/Prereviews.svelte';
	import ReviewStats from '#lib/review/ReviewStats.svelte';
	import HardRejectChecks from '#lib/review/HardRejectChecks.svelte';
	import ReviewFeedback from '#lib/review/ReviewFeedback.svelte';
	import Compensation from '#lib/review/Compensation.svelte';
	import HardwareBank from '#lib/review/HardwareBank.svelte';
	import { track } from '#lib/usage.js';
	import { queueFilters, saveQueueFilters, filtersFor, nextFilters, filtering } from '#lib/review/filters.svelte.js';

	const unseen = $derived(session.me?.unseen_feedback ?? 0);

	// Besides the three queues: HQ's feedback on your reviews, decided ships, (HQ and admins) every
	// rejection, pre-reviews, and the review stats.
	const EXTRA = $derived({
		feedback: { label: 'Review feedback', blurb: 'What HQ said about your reviews, with the review each is about.' },
		past: { label: 'Past reviews', blurb: 'Ships that have been decided. Open one to see what happened.' },
		...(canManageRejections(session.me) ? { rejected: { label: 'Rejected', blurb: 'Every rejected ship. Change a soft reject to hard or back, or undo a rejection.' } } : {}),
		...(canManageRejections(session.me) ? { checks: { label: 'Hard reject check', blurb: "Reviewers' hard rejects, waiting for HQ or an admin to agree before they take effect." } } : {}),
		...(canPrereview(session.me) ? { prereviews: { label: 'Pre-reviews', blurb: 'Have your own Claude pre-review the ships waiting, with a prompt to copy and an answer to paste back.' } } : {}),
		stats: { label: 'Review stats', blurb: "How the queues are doing: what's waiting, how many get rejected, where ships end up, and everyone's reviews." },
		pay: { label: 'Compensation', blurb: "What your reviews have earned, what's been paid, and invoices if you're paid in dollars." }
	});
	const wanted = $derived(page.url.searchParams.get('stage'));
	// Someone who only reviews hardware starts on its queue.
	const first = $derived(!canDecideStage(session.me, 'review') && canDecideStage(session.me, 'hardware') ? 'hardware' : 'review');
	const stage = $derived(STAGES[wanted] || EXTRA[wanted] ? wanted : first);
	const queue = $derived(!!STAGES[stage]);
	// Feedback from HQ since the site was opened counts too. (The feedback tab
	// does this itself, once it has checked it off.)
	if (untrack(() => stage) !== 'feedback') refresh().catch(() => {});
	const canDecide = $derived(queue && canDecideStage(session.me, stage));
	// Which tabs reviewers use (see lib/usage.js).
	$effect(() => track('page', `review.${stage}`, { page: 'review' }));

	let data = $state(null);
	let error = $state('');
	let nextMsg = $state('');
	let busy = $state(false);

	async function load(s) {
		error = '';
		// The queue as it was last seen, while it's asked for again.
		data = peek(`/review/queue?stage=${s}`) ?? null;
		try {
			const got = await get(`/review/queue?stage=${s}`);
			if (s === stage) data = got; // not if they've switched queue since
		} catch (e) {
			if (s === stage) error = e.message;
		}
	}
	$effect(() => {
		nextMsg = '';
		if (queue) load(stage);
	});

	// Other reviewers don't receive this offer's notifications. Refresh a
	// transient handoff after the next tick, or a hold when it expires.
	$effect(() => {
		if (!queue || !data) return;
		let nextChange = Infinity;
		for (const item of data.items) {
			if (item.assigning) nextChange = 0;
			else if (item.claim?.offered) {
				const expires = Date.parse(item.claim.expires_at);
				nextChange = Math.min(nextChange, Math.max(0, expires - Date.now()));
			}
		}
		if (!Number.isFinite(nextChange)) return;
		const timer = setTimeout(() => load(stage), Math.min(nextChange, 60_000) + 2200);
		return () => clearTimeout(timer);
	});

	// Ships the fraud check or HQ sent back to the reviewer who approved them,
	// to change their review: in a list of their own above the queue, the
	// viewer's own first. Only that reviewer gets them from Next, but anyone
	// can open one, so nothing's stuck if they're away.
	const returned = $derived((data?.items ?? []).filter((q) => q.returned).toSorted((a, b) => b.returned.to_me - a.returned.to_me));
	const waiting = $derived((data?.items ?? []).filter((q) => !q.returned));

	// Narrowing the list down: by category and language (which Next keeps to
	// as well), and by searching project names (which it doesn't). The
	// hardware queue's only category is CAD, and its filters are its own.
	const hardware = $derived(stage === 'hardware');
	const f = $derived(filtersFor(stage));
	const categoryChoices = $derived(hardware ? [['cad', 'CAD'], ['', 'Not CAD']] : [...Object.entries(CATEGORY_LABELS), ['', 'Uncategorized']]);
	const categoryLabel = (c) => (c ? (CATEGORY_LABELS[c] ?? c) : 'Uncategorized');
	const languageLabel = (l) => l || 'Unknown';
	// The languages in this queue, most ships first, plus any picked that
	// aren't in it right now, so they can still be unpicked.
	const languageChoices = $derived.by(() => {
		const counts = new Map();
		for (const q of waiting) counts.set(q.repo_language ?? '', (counts.get(q.repo_language ?? '') ?? 0) + 1);
		for (const l of f.languages) if (!counts.has(l)) counts.set(l, 0);
		return [...counts].toSorted(([a, x], [b, y]) => y - x || (a === '') - (b === '') || a.localeCompare(b));
	});
	const inCategory = (c) => waiting.filter((q) => (q.category ?? '') === c).length;
	function toggle(list, value) {
		f[list] = f[list].includes(value) ? f[list].filter((v) => v !== value) : [...f[list], value];
		saveQueueFilters();
	}
	function clearFilters() {
		f.categories = [];
		f.languages = [];
		queueFilters.search = '';
		saveQueueFilters();
	}
	const searchFor = $derived(queueFilters.search.trim().toLowerCase());
	const matching = $derived(
		waiting.filter(
			(q) =>
				(!f.categories.length || f.categories.includes(q.category ?? '')) &&
				(!f.languages.length || f.languages.includes(q.repo_language ?? '')) &&
				(!searchFor || q.project_name.toLowerCase().includes(searchFor))
		)
	);

	// Clicking a column's head sorts by it, again the other way, and a third
	// time goes back to the queue's own order (Express first, then oldest).
	const SORTS = {
		project: (q) => q.project_name.toLowerCase(),
		by: (q) => legalName(q.first_name, q.last_name).toLowerCase() || '\uffff',
		category: (q) => (q.category ? categoryLabel(q.category) : '\uffff'),
		language: (q) => q.repo_language?.toLowerCase() ?? '\uffff',
		claims: (q) => q.new_seconds,
		approved: (q) => q.approved_seconds ?? -1,
		shipped: (q) => q.submitted_at
	};
	function sortBy(key) {
		const now = queueFilters.sort;
		queueFilters.sort = now?.key !== key ? { key, desc: false } : !now.desc ? { key, desc: true } : null;
		saveQueueFilters();
	}
	const ariaSort = (key) => (queueFilters.sort?.key !== key ? 'none' : queueFilters.sort.desc ? 'descending' : 'ascending');
	const shown = $derived.by(() => {
		const sort = queueFilters.sort;
		const value = sort && SORTS[sort.key];
		if (!value) return matching;
		const dir = sort.desc ? -1 : 1;
		return matching.toSorted((a, b) => {
			const x = value(a);
			const y = value(b);
			return (x < y ? -1 : x > y ? 1 : 0) * dir;
		});
	});
	const FROM = { fraud: 'the fraud check', hq: 'HQ sign-off' };
	const returnedToMe = $derived(returned.filter((q) => q.returned.to_me).length);

	const openTab = (key) => goto(`?stage=${key}`, { replace: true, reset: false });
	// Arrow keys move between tabs (and open them); Home and End to the ends.
	function tabKey(e) {
		const keys = [...Object.keys(STAGES), ...Object.keys(EXTRA)];
		const at = keys.indexOf(stage);
		const to = { ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: keys.length - 1 }[e.key];
		if (to === undefined) return;
		e.preventDefault();
		const key = keys[(to + keys.length) % keys.length];
		openTab(key);
		document.getElementById(`tab-${key}`)?.focus();
	}

	async function next() {
		busy = true;
		nextMsg = '';
		try {
			const res = await api('POST', '/review/next', { stage, ...nextFilters(stage) });
			if (res) goto(`/review/${res.submission_id}`);
			else if (filtering(stage)) nextMsg = "Nothing left for you in the categories and languages you've picked. Clear them to get anything.";
			else nextMsg = "Nothing left for you here: everything's taken, skipped, or yours.";
		} catch (e) {
			nextMsg = e.message;
		} finally {
			busy = false;
		}
	}
</script>

<div class="page-head">
	<div class="stack-sm">
		<h1>Review</h1>
		<p class="muted">{(STAGES[stage] ?? EXTRA[stage]).blurb}</p>
	</div>
	<div class="row">
		<a class="btn small ghost" href="/review/templates">Feedback templates</a>
		{#if canDecide}
			<button class="btn primary" disabled={busy} onclick={next}>{busy ? 'Finding one…' : 'Next'}</button>
		{/if}
	</div>
</div>

<!-- A timed offer stays within reach even when the dashboard is long. -->
{#if canDecideStage(session.me, 'review') || canDecideStage(session.me, 'hardware')}
	<ShipNotify show={stage === 'review' || stage === 'hardware'} onchange={() => queue && load(stage)} />
{/if}

<ReviewDashboard />
<ReviewBonuses />
<DerbyTagline />

<!-- svelte-ignore a11y_interactive_supports_focus -->
<div class="tabs" role="tablist" aria-label="Review" onkeydown={tabKey}>
	{#each Object.entries(STAGES) as [key, s]}
		<button role="tab" id="tab-{key}" aria-controls="review-panel" aria-selected={stage === key} tabindex={stage === key ? 0 : -1} class:active={stage === key} onclick={() => openTab(key)}>
			{s.label}{#if data?.counts}{' '}<span class="tab-count">{data.counts[key]}</span>{/if}
		</button>
	{/each}
	{#each Object.entries(EXTRA) as [key, s]}
		<button role="tab" id="tab-{key}" aria-controls="review-panel" aria-selected={stage === key} tabindex={stage === key ? 0 : -1} class:active={stage === key} onclick={() => openTab(key)}>
			{s.label}{#if key === 'feedback' && unseen}{' '}<span class="tab-count unseen">{unseen}<span class="visually-hidden"> new</span></span>{/if}
		</button>
	{/each}
</div>

<div id="review-panel" role="tabpanel" aria-labelledby="tab-{stage}">

{#if stage === 'feedback'}
	<ReviewFeedback />
{:else if stage === 'prereviews'}
	<Prereviews />
{:else if stage === 'checks'}
	<HardRejectChecks />
{:else if stage === 'pay'}
	<Compensation />
{:else if stage === 'stats'}
	<ReviewStats />
{:else if !queue}
	{#key stage}<PastReviews mode={stage} />{/key}
{:else}
<div class="stack">
	{#if hardware && canDecide}<HardwareBank />{/if}
	{#if !canDecide}
		<p class="callout info small">You can look, but you can't decide ships in the {STAGES[stage].label.toLowerCase()} queue. An admin can give you that on the Admin page.</p>
	{/if}
	{#if nextMsg}<p class="callout info small" role="status">{nextMsg}</p>{/if}
	{#if error}<p class="callout warn">{error}</p>{/if}

	{#if returned.length}
		<section class="card returned" aria-labelledby="returned-head">
			<div class="returned-head">
				<h2 id="returned-head">Changes requested</h2>
				<span class="small muted">
					{returnedToMe ? `${returnedToMe} for you. ` : ''}Sent back by the fraud check or HQ to the reviewer who approved them. Next gives you yours first.
				</span>
			</div>
			<ul>
				{#each returned as q (q.id)}
					<li class:mine={q.returned.to_me}>
						<div class="what">
							<span><a class="name-link" href="/review/{q.id}">{q.project_name}</a> <span class="muted small">by <LegalName first={q.first_name} last={q.last_name} /></span></span>
							<span class="small">
								<span class="muted">{q.returned.by || 'Someone'} at {FROM[q.returned.from] ?? 'a later stage'}, for {q.returned.to_me ? 'you' : q.returned.to.name}:</span>
								{q.returned.note}
							</span>
						</div>
						<span class="small muted claim">
							{#if q.claim}{q.claim.user_id === session.me.id ? 'You' : q.claim.name}, until {time(q.claim.expires_at)}{/if}
						</span>
						<a class="btn small {q.returned.to_me ? 'primary' : 'ghost'}" href="/review/{q.id}">{q.returned.to_me ? 'Change it' : 'Open'}</a>
					</li>
				{/each}
			</ul>
		</section>
	{/if}

	{#if waiting.length}
		<section class="card filters" aria-label="Filter the queue">
			<input class="search" type="search" placeholder="Search projects by name" aria-label="Search projects by name" bind:value={queueFilters.search} />
			<div class="filter-row" role="group" aria-label="Categories">
				<span class="small muted">Category</span>
				{#each categoryChoices as [key, label]}
					{@const n = inCategory(key)}
					{#if n || f.categories.includes(key)}
						<button class="chip" aria-pressed={f.categories.includes(key)} onclick={() => toggle('categories', key)}>{label} <span class="chip-count">{n}</span></button>
					{/if}
				{/each}
			</div>
			<div class="filter-row" role="group" aria-label="Languages">
				<span class="small muted">Language</span>
				{#each languageChoices as [language, n] (language)}
					<button class="chip" aria-pressed={f.languages.includes(language)} onclick={() => toggle('languages', language)}>{languageLabel(language)} <span class="chip-count">{n}</span></button>
				{/each}
			</div>
			{#if filtering(stage) || searchFor}
				<p class="small muted">
					Showing {shown.length} of {waiting.length}.{#if filtering(stage)}{' '}Next only gives you ships in the categories and languages picked, besides your own claim and ships sent back to you.{/if}
					<button class="link-btn" onclick={clearFilters}>Clear</button>
				</p>
			{/if}
		</section>
	{/if}

	{#if shown.length}
		<div class="card table-wrap">
			<table class="queue">
				<thead>
					<tr>
						{#snippet head(key, label, num = false)}
							<th class:num aria-sort={ariaSort(key)}>
								<button class="sort" onclick={() => sortBy(key)}>{label}<span class="arrow" aria-hidden="true">{queueFilters.sort?.key === key ? (queueFilters.sort.desc ? '↓' : '↑') : ''}</span></button>
							</th>
						{/snippet}
						{@render head('project', 'Project')}{@render head('by', 'By')}{@render head('category', 'Category')}{@render head('language', 'Language')}{@render head('claims', 'Claims', true)}
						{#if stage !== 'review'}{@render head('approved', 'Approved', true)}<th>Reviewer</th>{/if}
						{@render head('shipped', 'Shipped')}<th>Who's on it</th><th></th>
					</tr>
				</thead>
				<tbody>
					{#each shown as q (q.id)}
						<tr>
							<td>
								<div class="stack-sm">
									<span>{#if q.priority}<span class="badge warn">Priority</span> {/if}{#if q.reship}<span class="badge info" title={q.changes ? `What changed: ${q.changes}` : 'Approved before'}>Re-ship</span> {/if}{#if q.hardware && !hardware}<span class="badge">Hardware</span> {/if}<a class="name-link" href="/review/{q.id}">{q.project_name}</a></span>
									{#if q.fraud_reasons?.length || (q.override_reason && !q.journal_md)}
										<span class="pill-row">
											{#each q.fraud_reasons as r}<span class="badge warn tiny">{reasonLabel(r)}</span>{/each}
											{#if q.override_reason && !q.journal_md}<span class="badge info tiny" title={q.override_reason}>{q.journal ? 'Over its journal' : 'Over Hackatime'}</span>{/if}
										</span>
									{/if}
								</div>
							</td>
							<td><LegalName first={q.first_name} last={q.last_name} />{#if q.mine} <span class="badge">You</span>{/if}</td>
							<td class="small">{#if q.category}{categoryLabel(q.category)}{:else}<span class="muted">–</span>{/if}</td>
							<td class="small">{#if q.repo_language}{q.repo_language}{:else}<span class="muted">–</span>{/if}</td>
							<td class="num">{#if q.journal_md}<span class="muted" title="A JOURNAL.md ship claims no hours: the reviewer sets them">–</span>{:else}{hours(q.new_seconds)}{/if}</td>
							{#if stage !== 'review'}
								<td class="num">{hours(q.approved_seconds)}</td>
								<td class="small">{q.reviewer_name ?? '–'}</td>
							{/if}
							<td class="small">{date(q.submitted_at)}</td>
							<td class="small">
								{#if q.assigning}
									Offering to waiting reviewers…
								{:else if q.claim?.offered}
									Held for {q.claim.user_id === session.me.id ? 'you' : q.claim.name} until {time(q.claim.expires_at)}
								{:else if q.claim}
									{q.claim.user_id === session.me.id ? 'You' : q.claim.name}, until {time(q.claim.expires_at)}
								{:else}<span class="muted" aria-label="Nobody">–</span>{/if}
								{#if q.skipped_by_me}<br /><span class="muted">You skipped it</span>{/if}
							</td>
							<td class="open"><a class="btn small {q.mine ? 'ghost' : 'primary'}" href="/review/{q.id}">{q.mine ? 'View' : 'Open'}</a></td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{:else if waiting.length}
		<div class="card dashed"><p class="muted">Nothing waiting here matches. <button class="link-btn" onclick={clearFilters}>Clear the filters</button></p></div>
	{:else if data && !returned.length}
		<div class="card dashed"><p class="muted">Nothing waiting here.</p></div>
	{/if}
</div>
{/if}
</div>

<style>
	.tiny { font-size: 17px; padding: 0 8px; }

	/* The filters above the queue: a search, then a row of toggles each for
	   categories and languages, with how many ships are in each. */
	.filters { gap: 12px; }
	.search { max-width: 420px; }
	.filter-row { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 8px; }
	.filter-row > .small { min-width: 6em; }
	.chip { display: inline-flex; align-items: center; gap: 6px; padding: 2px 12px; font: inherit; font-size: 19px; color: var(--text); background: rgb(0 0 0 / 0.3); border: 0; border-radius: 999px; box-shadow: inset 0 0 0 1px var(--deep); cursor: pointer; }
	.chip:hover { filter: brightness(1.2); }
	.chip[aria-pressed='true'] { background: var(--head); box-shadow: none; }
	.chip-count { font-size: 0.8em; color: var(--muted); font-variant-numeric: tabular-nums; }
	.chip[aria-pressed='true'] .chip-count { color: inherit; }
	/* Column heads that sort. */
	/* The queue has up to ten columns: tighter than the site's tables, so it
	   fits the card without scrolling sideways, and the button never wraps. */
	.queue { font-size: 20px; }
	.queue :is(th, td) { padding: 8px 10px; }
	.queue thead th { font-size: 21px; }
	.queue .open { width: 1%; white-space: nowrap; text-align: right; }
	th .sort { padding: 0; font: inherit; color: inherit; background: none; border: 0; cursor: pointer; white-space: nowrap; }
	th .sort:hover { text-decoration: underline; }
	th .arrow { display: inline-block; min-width: 1em; }
	.num { text-align: right; font-variant-numeric: tabular-nums; }
	/* Changes requested: a short list above the queue, the viewer's own
	   marked with the info edge. */
	.returned { padding: 0; overflow: hidden; }
	.returned-head { display: flex; flex-wrap: wrap; align-items: baseline; justify-content: space-between; gap: 4px 12px; padding: 12px 16px; }
	.returned h2 { font-size: 24px; margin: 0; }
	.returned ul { list-style: none; margin: 0; padding: 0; }
	.returned li { display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: 6px 14px; padding: 10px 16px; border-top: 1px solid var(--deep); }
	.returned li.mine { box-shadow: inset 4px 0 0 var(--info); }
	.returned .what { display: flex; flex-direction: column; gap: 2px; min-width: 0; }
	.returned .what .small { overflow-wrap: anywhere; white-space: pre-line; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
	@media (max-width: 560px) {
		.returned li { grid-template-columns: minmax(0, 1fr) auto; }
		.returned .claim { grid-column: 1 / -1; grid-row: 2; }
	}
	.tab-count.unseen { background: var(--new); color: #000; text-shadow: none; font-weight: 700; }
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
	.tab-count { display: inline-block; min-width: 1.6em; padding: 0 8px; border-radius: 999px; background: rgb(0 0 0 / 0.3); font-size: 0.8em; text-align: center; font-variant-numeric: tabular-nums; }
	/* The project name opens the ship, like its Open button. */
	.name-link { color: inherit; text-decoration: none; }
	.name-link:hover, .name-link:focus-visible { text-decoration: underline; }
</style>
