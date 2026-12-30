<script>
	// How reviewers use the platform (GET /admin/usage; backend/api/usage.go),
	// under the counts on the admin page's Review stats, for the same days:
	// what they open, look at and edit on a ship, which tabs and pages they
	// use, how each person reviews, and when reviews happen. Staff pages send
	// the events (lib/usage.js); participants are never tracked.
	import { onMount } from 'svelte';
	import { get } from '../api.js';
	import { hours } from '../format.js';

	let { from, to } = $props();
	let reviewer = $state('');
	let everyone = $state([]); // for the filter, from the last load without one
	let data = $state(null);
	let templates = $state([]);
	let loading = $state(false);
	let error = $state('');

	async function load() {
		loading = true;
		error = '';
		const who = reviewer;
		try {
			data = await get(`/admin/usage?from=${from}&to=${to}${who ? `&reviewer=${who}` : ''}`);
			if (!who) everyone = data.people;
		} catch (e) {
			error = e.message;
		} finally {
			loading = false;
		}
	}
	// Again whenever the days or the reviewer change.
	$effect(() => {
		load();
	});
	onMount(() => {
		get('/review/templates').then((t) => (templates = t)).catch(() => {});
	});

	// What each slug is, in words.
	const NAMES = {
		demo: 'Demo',
		repo: 'Repo',
		screenshot: 'Screenshot',
		telescreen: 'Telescreen',
		'telescreen-hackatime': 'Hackatime in Telescreen',
		github: 'GitHub',
		'github-commit': 'A GitHub commit',
		'internal:review': 'Another ship',
		'read-description': 'The whole description',
		project: 'Project and maker',
		'project-info': 'Project info, folded on the Lapse tab',
		'lapse.fullscreen': 'Lapse fullscreen',
		'lapse.switch': 'Lapse: another recording, in fullscreen',
		'lapse.previous': 'Lapse: previous recording',
		'lapse.next': 'Lapse: next recording',
		'checks-summary': 'Checks summary',
		'tab.checks': 'Checks tab',
		'tab.prereview': 'Pre-review tab',
		'tab.github': 'GitHub tab',
		'tab.hackatime': 'Hackatime tab',
		'tab.lapse': 'Lapse tab',
		'tab.hardware': 'Hardware tab',
		'hw.fart': 'A repo in FART',
		'hw.tick': 'Ticked a hardware checklist step',
		'hw.step': 'What a hardware checklist step checks',
		'hw.file': 'A design file on GitHub',
		'lapse.play': 'Played a timelapse',
		'lapse.speed': 'Timelapse speed',
		'lapse.open': 'A timelapse on Lapse',
		unified: 'Unified YSWS fields',
		decision: 'Decision form',
		hours: 'Hours',
		feedback: 'Feedback for them',
		notes: 'Justification / notes',
		'reviewer-feedback': 'Feedback for the reviewer (HQ)',
		'technical-features': 'Technical features',
		'deflation-reason': 'Why deflated',
		'override-reason': 'Why over Hackatime',
		'send-to-fraud': 'Send to fraud check',
		'reviewer-note': 'Note on the maker',
		comment: 'Comment',
		'comment-internal': 'Comment: reviewers only',
		'edit.technical-features': 'HQ edit: technical features',
		'edit.justification': 'HQ edit: justification',
		'choice.approve': 'Approve',
		'choice.soft-reject': 'Soft reject',
		'choice.hard-reject': 'Hard reject',
		'choice.send-back': 'Send back',
		'next-review': 'Next review',
		claim: 'Claim',
		'claim.renew': 'Renew claim',
		'edit-review': 'Edit the review (HQ)',
		emporium: 'Let into the Emporium',
		'hardware-bank.claim': 'Claim the hardware bank'
	};
	const QUEUE_TABS = { feedback: 'review feedback', review: 'first review queue', hardware: 'hardware queue', fraud: 'fraud check queue', hq: 'HQ sign-off queue', past: 'past reviews', rejected: 'rejected',
		checks: 'hard reject check', prereviews: 'pre-reviews', stats: 'review stats', pay: 'compensation' };
	const ADMIN_TABS = { reviewers: 'review stats', usage: 'review stats', review: 'review settings', blocked: "can't ship again", stamps: 'special stamp types',
		boxes: 'box types', shop: 'shop items', pay: 'reviewer pay', audit: 'audit log' };
	function name(target) {
		if (NAMES[target]) return NAMES[target];
		if (target.startsWith('template.')) return templates.find((t) => `template.${t.id}` === target)?.title ?? `Template #${target.slice(9)}`;
		if (target.startsWith('theme.')) return `Theme: ${target.slice(6)}`;
		if (target.startsWith('review.')) return `Review: ${QUEUE_TABS[target.slice(7)] ?? target.slice(7)}`;
		if (target.startsWith('admin.')) return `Admin: ${ADMIN_TABS[target.slice(6)] ?? target.slice(6)}`;
		if (target.startsWith('internal:')) return `/${target.slice(9)}`;
		return target;
	}

	const of = (kind) => (data?.targets ?? []).filter((t) => t.kind === kind);
	// Ships opened on the review page: what the other numbers are a share of.
	const shipsOpened = $derived(of('page').find((t) => t.target === 'review.ship')?.ships ?? 0);
	const share = (t) => (shipsOpened ? Math.min(t.ships / shipsOpened, 1) : 0);
	const pct = (x) => `${Math.round(x * 100)}%`;
	const minutes = (ms) => {
		const s = Math.round(ms / 1000);
		return s < 60 ? `${s}s` : s < 3600 ? `${Math.floor(s / 60)}m ${s % 60}s` : `${Math.floor(s / 3600)}h ${Math.round((s % 3600) / 60)}m`;
	};

	// The ship lists: each a share of ships opened, most first.
	const lists = $derived([
		{ key: 'link', title: 'Opened', blurb: 'Resources opened from a ship', rows: of('link'), value: (t) => `${t.uses}` },
		{ key: 'view', title: 'Looked at', blurb: 'Parts on screen, median time per ship', rows: of('view').toSorted((a, b) => b.total_ms - a.total_ms), value: (t) => minutes(t.median_ms) },
		{ key: 'edit', title: 'Edited', blurb: 'Fields changed, once per ship', rows: of('edit').filter((t) => !t.target.startsWith('choice.')), value: (t) => `${t.uses}` },
		{ key: 'panel', title: 'Tabs opened', blurb: 'Clicked to, besides the first', rows: of('panel'), value: (t) => `${t.uses}` }
	]);
	const choices = $derived(of('edit').filter((t) => t.target.startsWith('choice.')));
	const actions = $derived(of('action'));
	const pages = $derived(of('page').filter((t) => t.target !== 'review.ship'));

	const people = $derived(data?.people ?? []);
	const reviewersList = $derived(people.filter((p) => p.reviews || p.ships_opened));
	const ratio = (a, b) => (b ? a / b : 0);

	// Reviews by weekday and hour, Eastern.
	const DAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];
	const cells = $derived.by(() => {
		const grid = Array.from({ length: 7 }, () => Array(24).fill(0));
		for (const c of data?.heatmap ?? []) grid[c.weekday - 1][c.hour] = c.reviews;
		return grid;
	});
	const busiest = $derived(Math.max(1, ...cells.flat()));
	const linksTotal = $derived(people.reduce((n, p) => n + p.links, 0));
	// Time on screen per ship: the parts overlap (the project stays in view
	// beside the tabs), so this is the longest part's, not their sum.
	const lookTotal = $derived(Math.max(0, ...of('view').map((t) => t.total_ms)));
	const timed = $derived(people.filter((p) => p.timed));
</script>

<div class="stack usage">
	<div class="controls">
		<h2>How reviewers use it</h2>
		<label class="who">
			Reviewer
			<select bind:value={reviewer}>
				<option value="">Everyone</option>
				{#each everyone as p (p.id)}<option value={String(p.id)}>{p.name}</option>{/each}
			</select>
		</label>
	</div>

	<p class="small muted">
		Recorded on reviewer and admin pages only, as names of things (never anything typed). Shares are of the ships opened on the review page in these days.
		Tracking started when this was deployed, so earlier days show decisions but no usage.
	</p>

	{#if error}<p class="callout warn">{error}</p>{/if}

	{#if data}
		<div class="card frame" class:loading>
			<div class="headline">
				<div><strong>{shipsOpened.toLocaleString()}</strong><span>ships opened</span></div>
				<div>
					<strong>{timed.length ? minutes(1000 * timed.reduce((n, p) => n + p.median_seconds * p.timed, 0) / timed.reduce((n, p) => n + p.timed, 0)) : '–'}</strong>
					<span>typical time per review</span>
				</div>
				<div><strong>{shipsOpened ? (linksTotal / shipsOpened).toFixed(1) : '–'}</strong><span>resources opened per ship</span></div>
				<div><strong>{shipsOpened ? minutes(lookTotal / shipsOpened) : '–'}</strong><span>on screen per ship</span></div>
			</div>

			<div class="lists">
				{#each lists as l (l.key)}
					<section class="rank">
						<h3>{l.title}</h3>
						<p class="small muted">{l.blurb}</p>
						{#if l.rows.length}
							<ol>
								{#each l.rows as t (t.target)}
									<li title="{t.uses} times by {t.people} {t.people === 1 ? 'person' : 'people'}, on {t.ships} ships">
										<span class="label">{name(t.target)}</span>
										<span class="value">{l.value(t)}</span>
										<span class="meter"><span class="run" style:width={pct(share(t))}></span></span>
										<span class="share">{shipsOpened ? `${pct(share(t))} of ships` : ''}</span>
									</li>
								{/each}
							</ol>
						{:else}
							<p class="small muted empty">Nothing yet.</p>
						{/if}
					</section>
				{/each}
			</div>
		</div>

		<div class="card table-wrap people">
			<div class="card-title"><h3>How each person reviews</h3><span class="muted note">Decisions in the period, redos left out</span></div>
			{#if reviewersList.length}
				<table>
					<thead>
						<tr>
							<th>Reviewer</th>
							<th class="num" title="Decisions on ships">Reviews</th>
							<th class="num" title="Median time from first opening the ship to deciding, where the opening was recorded">Time each</th>
							<th class="num">Approved</th>
							<th class="num">Soft rej.</th>
							<th class="num" title="Hard rejects, and how many HQ or an admin softened">Hard rej.</th>
							<th class="num" title="First-review approvals the fraud check or HQ sent back">Sent back</th>
							<th class="num" title="Of the hours claimed by ships they approved at the first review">Hours kept</th>
							<th class="num" title="Approvals they deflated · approvals over Hackatime">Deflated · over</th>
							<th class="num" title="Median length of what they wrote to the maker">Feedback</th>
							<th class="num" title="Resources opened per ship opened">Links/ship</th>
							<th class="num" title="Time on screen per ship opened">Look/ship</th>
						</tr>
					</thead>
					<tbody>
						{#each reviewersList as p (p.id)}
							<tr>
								<td>{p.name}</td>
								<td class="num">{p.reviews}</td>
								<td class="num">{p.timed ? minutes(p.median_seconds * 1000) : '–'}</td>
								<td class="num">{p.reviews ? pct(ratio(p.approvals, p.reviews)) : '–'}</td>
								<td class="num">{p.soft_rejects}</td>
								<td class="num">{p.hard_rejects}{#if p.hard_rejects_softened}<span class="muted"> ({p.hard_rejects_softened} softened)</span>{/if}</td>
								<td class="num">{p.approvals_sent_back}</td>
								<td class="num">{p.seconds_claimed ? pct(ratio(p.seconds_approved, p.seconds_claimed)) : '–'}<span class="muted small-num">{p.seconds_claimed ? ` of ${hours(p.seconds_claimed)}` : ''}</span></td>
								<td class="num">{p.deflated} · {p.over_hackatime}</td>
								<td class="num">{p.median_feedback_chars ? `${Math.round(p.median_feedback_chars)} chars` : '–'}</td>
								<td class="num">{p.ships_opened ? ratio(p.links, p.ships_opened).toFixed(1) : '–'}</td>
								<td class="num">{p.ships_opened ? minutes(ratio(p.view_ms, p.ships_opened)) : '–'}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			{:else}
				<p class="small muted">No reviews in this period.</p>
			{/if}
		</div>

		<div class="card frame lower">
			<section>
				<h3>When reviews happen</h3>
				<p class="small muted">Reviews by weekday and hour, Eastern. Darker is busier; the busiest hour had {busiest}.</p>
				<div class="heat" role="table" aria-label="Reviews by weekday and hour">
					<span></span>
					{#each { length: 24 } as _, h}<span class="hour" role="columnheader">{h % 3 === 0 ? h : ''}</span>{/each}
					{#each cells as row, d}
						<span class="day" role="rowheader">{DAYS[d]}</span>
						{#each row as n, h}
							<span class="cell" role="cell" style:--a={n / busiest} title="{DAYS[d]} {h}:00: {n} review{n === 1 ? '' : 's'}"></span>
						{/each}
					{/each}
				</div>
			</section>
			<section>
				<h3>Choices and actions</h3>
				<p class="small muted">Decisions picked on the form (once per ship), templates and buttons</p>
				<ol class="plain">
					{#each [...choices, ...actions] as t (t.kind + t.target)}
						<li><span>{name(t.target)}</span><span class="num">{t.uses}</span></li>
					{:else}
						<li class="muted">Nothing yet.</li>
					{/each}
				</ol>
			</section>
			<section>
				<h3>Pages and tabs</h3>
				<p class="small muted">Visits by reviewers and admins</p>
				<ol class="plain">
					{#each pages as t (t.target)}
						<li><span>{name(t.target)}</span><span class="num">{t.uses}<span class="muted"> · {t.people} {t.people === 1 ? 'person' : 'people'}</span></span></li>
					{:else}
						<li class="muted">Nothing yet.</li>
					{/each}
				</ol>
			</section>
		</div>
	{/if}
</div>

<style>
	.controls { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 10px 16px; }
	.controls h2 { font-size: 32px; }
	.who { display: flex; align-items: center; gap: 8px; font-size: 20px; }
	.who select { max-width: 14em; }
	.loading { opacity: 0.55; }
	h3 { margin: 0; font-size: 26px; font-weight: 400; }

	/* One frame: the figures, then four ranked lists divided by rules. */
	.frame { padding: 0; overflow: hidden; }
	.headline { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 11em), 1fr)); border-bottom: 1px solid var(--deep); }
	.headline > div { display: flex; flex-direction: column; gap: 2px; padding: 12px 18px; min-width: 0; }
	.headline > div + div { border-left: 1px solid var(--deep); }
	.headline strong { font-size: 34px; font-weight: 400; line-height: 1.05; font-variant-numeric: tabular-nums; }
	.headline span { font-size: 19px; color: var(--muted); }
	.lists { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 260px), 1fr)); }
	.rank { padding: 12px 18px 16px; min-width: 0; border-top: 1px solid var(--deep); margin-top: -1px; border-left: 1px solid var(--deep); margin-left: -1px; }
	.rank > p { margin: 0 0 10px; font-size: 19px; }
	.rank ol { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 10px; }
	.rank li { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 3px 10px; font-size: 21px; }
	.label { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.value { text-align: right; font-variant-numeric: tabular-nums; }
	.meter { grid-column: 1 / -1; height: 6px; border-radius: 999px; background: var(--deep); overflow: hidden; }
	.run { display: block; height: 100%; min-width: 2px; border-radius: inherit; background: var(--info); }
	.share { grid-column: 1 / -1; font-size: 17px; color: var(--muted); margin-top: -2px; }
	.empty { margin: 0; }

	.num { text-align: right; font-variant-numeric: tabular-nums; white-space: nowrap; }
	/* Twelve columns: a little smaller than the site's tables, names on one line. */
	.people { padding: 0; }
	.people .card-title { padding: 16px 18px 6px; flex-wrap: wrap; }
	.people table { font-size: 20px; }
	.people :is(th, td) { padding: 9px 10px; }
	.people td:first-child { white-space: nowrap; }
	.small-num { font-size: 0.8em; }
	.note { font-size: 19px; }

	.lower { display: grid; grid-template-columns: minmax(0, 1fr); }
	@media (min-width: 1000px) { .lower { grid-template-columns: minmax(0, 2fr) minmax(0, 1fr) minmax(0, 1fr); } }
	.lower section { padding: 12px 18px 16px; min-width: 0; border-top: 1px solid var(--deep); margin-top: -1px; border-left: 1px solid var(--deep); margin-left: -1px; }
	.lower section > p { margin: 0 0 10px; font-size: 19px; }
	.heat { display: grid; grid-template-columns: 2.6em repeat(24, minmax(0, 1fr)); gap: 2px; font-size: 16px; }
	.hour { color: var(--muted); text-align: left; }
	.day { color: var(--muted); align-self: center; }
	.cell { aspect-ratio: 1; border-radius: 3px; background: color-mix(in srgb, var(--info) calc(var(--a) * 100%), var(--deep)); }
	.plain { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 6px; font-size: 21px; }
	.plain li { display: flex; justify-content: space-between; gap: 12px; }
	.plain li > span:first-child { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
