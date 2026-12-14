<script>
	// Everyone with a project to show (GET /api/people), the most approved
	// hours first or sorted another way, and a search by the name they go by.
	// Each opens their profile. Anyone signed in can see it.
	import { get, peek } from '#lib/api.js';
	import { session } from '#lib/session.svelte.js';
	import { hours } from '#lib/format.js';
	import PeopleTabs from '#lib/PeopleTabs.svelte';

	// The ways the list can be sorted (api/people.go's peopleSorts).
	const SORTS = [
		{ id: 'hours', label: 'Approved hours' },
		{ id: 'stamps', label: 'Stamps' },
		{ id: 'tickets', label: 'Tickets' },
		{ id: 'stars', label: 'Stars' },
		{ id: 'joined', label: 'Date joined' }
	];
	const joined = (iso) => new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });

	let q = $state('');
	let sort = $state('hours');
	let people = $state(peek('/people') ?? null);
	let error = $state('');
	let failedPictures = $state({});

	// Searched as they type, a moment after they stop.
	// Only the latest search's answer counts, whichever comes back last.
	let timer;
	let latest = '';
	$effect(() => {
		const query = new URLSearchParams();
		if (q.trim()) query.set('q', q.trim());
		if (sort !== 'hours') query.set('sort', sort);
		const path = query.size ? `/people?${query}` : '/people';
		latest = path;
		clearTimeout(timer);
		timer = setTimeout(
			() => {
				get(path)
					.then((found) => {
						if (path !== latest) return;
						people = found;
						error = '';
					})
					.catch((e) => {
						if (path === latest) error = e.message;
					});
			},
			q ? 250 : 0
		);
		return () => clearTimeout(timer);
	});
</script>

<svelte:head><title>People on Crossroads</title></svelte:head>

{#if !session.me}
	<div class="people loading" role="status"><span class="visually-hidden">Loading…</span></div>
{:else}
<div class="stack-lg">
	<div class="stack">
		<PeopleTabs bind:q bind:sort sorts={SORTS} searchLabel="Find someone by name" searchHint="Find someone" />
	</div>

	{#if error}<p class="callout warn">{error}</p>{/if}

	{#if people === null}
		<div class="people loading" role="status"><span class="visually-hidden">Loading…</span></div>
	{:else if !people.length}
		<p class="muted">{q.trim() ? `Nobody called “${q.trim()}” has a project yet.` : 'Nobody has a project yet.'}</p>
	{:else}
		<!-- One panel, a row each; the numbers in columns, the one it's sorted by bright. -->
		<div class="people" data-sort={sort}>
			<div class="row-grid labels" aria-hidden="true">
				<span></span>
				<span>Approved</span>
				<span>Projects</span>
				<span>Stamps</span>
				<span>Tickets</span>
				<span>Stars</span>
				<span>Joined</span>
			</div>
			<ul role="list">
				{#each people as p (p.id)}
					<li>
						<a class="row-grid person" href="/people/{p.id}">
							<span class="who">
								{#if p.slack_id && !failedPictures[p.id]}
									<img class="picture" src="https://cachet.dunkirk.sh/users/{p.slack_id}/r" alt="" loading="lazy" onerror={() => (failedPictures[p.id] = true)} />
								{:else}
									<span class="picture initial" aria-hidden="true">{p.name.slice(0, 1)}</span>
								{/if}
								<span class="name">{p.name}</span>
							</span>
							<!-- Each number's word is for screen readers, and written out when narrow. -->
							<span class="numbers">
								<span class="hours"><b>{hours(p.approved_seconds)}</b>{' '}<span class="unit">approved</span></span>
								<span class="projects"><b>{p.projects}</b>{' '}<span class="unit">project{p.projects === 1 ? '' : 's'}</span></span>
								<span class="stamps"><b>{p.stamps}</b>{' '}<span class="unit">stamp{p.stamps === 1 ? '' : 's'}</span></span>
								<span class="tickets"><b>{p.tickets}</b>{' '}<span class="unit">ticket{p.tickets === 1 ? '' : 's'}</span></span>
								<span class="stars"><b>{p.stars}</b>{' '}<span class="unit">star{p.stars === 1 ? '' : 's'}</span></span>
								<span class="joined"><span class="unit">joined</span>{' '}<b>{joined(p.joined_at)}</b></span>
							</span>
						</a>
					</li>
				{/each}
			</ul>
		</div>
	{/if}
</div>
{/if}

<style>
	.people { background: var(--car-bg); border-radius: var(--radius); overflow: hidden; }
	.people ul { margin: 0; padding: 0; list-style: none; }
	.people li + li { border-top: 1px solid rgb(255 255 255 / 0.1); }
	.row-grid {
		display: grid;
		grid-template-columns: minmax(0, 1fr) repeat(5, 92px) 140px;
		align-items: center;
		column-gap: 20px;
		padding: 0 32px;
	}
	.labels { padding-block: 14px 10px; font-size: 21px; color: var(--muted); background: var(--navy); }
	.labels > span, .numbers > span { text-align: right; }
	.person { padding-block: 16px; color: var(--text); text-decoration: none; transition: background 0.15s; }
	.person:hover { background: rgb(255 255 255 / 0.06); }
	.person:hover .name { text-decoration: underline; text-underline-offset: 6px; text-decoration-thickness: 2px; }
	.who { display: flex; align-items: center; gap: 18px; min-width: 0; }
	.picture { flex: none; width: 52px; height: 52px; border-radius: 50%; object-fit: cover; }
	.picture.initial { display: grid; place-items: center; font-size: 28px; background: var(--navy-deep); color: var(--text); }
	.name { font-size: 34px; line-height: 1.1; overflow-wrap: anywhere; }
	/* Wide, the numbers are cells of the row's grid. */
	.numbers { display: contents; }
	.numbers b { font-size: 26px; font-variant-numeric: tabular-nums; color: var(--faint); }
	.unit { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
	/* The column it's sorted by stands out. */
	[data-sort='hours'] .hours b, [data-sort='stamps'] .stamps b, [data-sort='tickets'] .tickets b,
	[data-sort='stars'] .stars b, [data-sort='joined'] .joined b { color: var(--text); }
	[data-sort='hours'] .labels > :nth-child(2), [data-sort='stamps'] .labels > :nth-child(4),
	[data-sort='tickets'] .labels > :nth-child(5), [data-sort='stars'] .labels > :nth-child(6),
	[data-sort='joined'] .labels > :nth-child(7) { color: var(--text); }

	.loading { min-height: 420px; opacity: 0.45; }
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }

	/* Narrow: the numbers go under the name, written out in a line. */
	@media (max-width: 1100px) {
		.labels { display: none; }
		.person { display: flex; flex-direction: column; align-items: stretch; gap: 6px; padding: 14px 20px 16px; }
		.numbers { display: flex; flex-wrap: wrap; gap: 2px 18px; padding-left: 70px; font-size: 22px; line-height: 1.4; color: var(--faint); }
		.numbers > span { white-space: nowrap; }
		.numbers > .joined { display: none; }
		[data-sort='joined'] .numbers > .joined { display: inline; }
		.numbers b { font-size: inherit; }
		.unit { position: static; width: auto; height: auto; overflow: visible; clip-path: none; }
		.name { font-size: 30px; }
	}
</style>
