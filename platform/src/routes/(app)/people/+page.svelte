<script>
	// Everyone with a project to show (GET /api/people), the most approved
	// hours first, and a search by the name they go by. Each opens their
	// profile. Admins only for now: everyone else gets to a profile by its
	// link, and the API won't list anyone for them.
	import { get, peek } from '#lib/api.js';
	import { session, isAdmin } from '#lib/session.svelte.js';
	import { hours } from '#lib/format.js';

	let q = $state('');
	let people = $state(peek('/people') ?? null);
	let error = $state('');
	let failedPictures = $state({});

	// Searched as they type, a moment after they stop.
	// Only the latest search's answer counts, whichever comes back last.
	let timer;
	let latest = '';
	$effect(() => {
		if (!isAdmin()) return;
		const path = q.trim() ? `/people?q=${encodeURIComponent(q.trim())}` : '/people';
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
	<div class="project-row ghost" role="status"><span class="visually-hidden">Loading…</span></div>
{:else if !isAdmin()}
	<div class="stack">
		<h1>People</h1>
		<p>This page isn't open yet.</p>
		<p><a class="btn ghost" href="/people/{session.me.id}">Your profile</a></p>
	</div>
{:else}
<div class="stack-lg">
	<div class="row between">
		<h1>People</h1>
		{#if session.me}<a class="btn ghost" href="/people/{session.me.id}">Your profile</a>{/if}
	</div>
	<p class="small muted">Everyone building for Crossroads, and their projects. The most hours approved come first. Only admins can see this list for now.</p>

	<label class="field search">
		<span>Find someone</span>
		<input type="search" bind:value={q} placeholder="Their name" maxlength="60" />
	</label>

	{#if error}<p class="callout warn">{error}</p>{/if}

	{#if people === null}
		<div class="project-row ghost" role="status"><span class="visually-hidden">Loading…</span></div>
	{:else}
		<div class="stack">
			{#each people as p (p.id)}
				<a class="project-row" href="/people/{p.id}">
					<span class="who">
						{#if p.slack_id && !failedPictures[p.id]}
							<img class="picture" src="https://cachet.dunkirk.sh/users/{p.slack_id}/r" alt="" loading="lazy" onerror={() => (failedPictures[p.id] = true)} />
						{:else}
							<span class="picture initial" aria-hidden="true">{p.name.slice(0, 1)}</span>
						{/if}
						<span class="stack-sm">
							<span class="name">{p.name}</span>
							<span class="meta">{hours(p.approved_seconds)} approved · {p.projects} project{p.projects === 1 ? '' : 's'}</span>
						</span>
					</span>
				</a>
			{:else}
				<p class="muted">{q.trim() ? `Nobody called “${q.trim()}” has a project yet.` : 'Nobody has a project yet.'}</p>
			{/each}
		</div>
	{/if}
</div>
{/if}

<style>
	.search { max-width: 520px; }
	.who { display: flex; align-items: center; gap: 20px; min-width: 0; }
	.picture { flex: none; width: 64px; height: 64px; border-radius: 50%; object-fit: cover; }
	.picture.initial { display: grid; place-items: center; font-size: 34px; background: var(--navy-deep); color: var(--text); }
	.name { overflow-wrap: anywhere; }
	.ghost { min-height: 110px; opacity: 0.45; }
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
	@media (max-width: 640px) {
		.picture { width: 48px; height: 48px; }
		.picture.initial { font-size: 26px; }
	}
</style>
