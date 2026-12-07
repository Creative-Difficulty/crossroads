<script>
	// Someone's profile (GET /api/people/{id}): their projects as postcards,
	// with the special stamps they've stuck on them, the way anyone signed in
	// sees them. Nothing private: no ships, feedback or Hackatime, and the name
	// they go by rather than their full name (backend/api/people.go).
	import { page } from '$app/state';
	import { get, peek } from '#lib/api.js';
	import ProjectPostcard from '#lib/ProjectPostcard.svelte';
	import { hours, slackProfile } from '#lib/format.js';
	import { isAdmin } from '#lib/session.svelte.js';

	// What other people see of a project's status. A ship that wasn't
	// approved isn't anyone else's business, so there's no "Rejected".
	const STATUSES = {
		approved: { label: 'Approved', tone: 'good' },
		in_review: { label: 'In review', tone: 'info' },
		building: { label: 'Building', tone: '' }
	};
	const joined = (iso) => new Date(iso).toLocaleDateString(undefined, { month: 'long', year: 'numeric' });

	const path = $derived(`/people/${page.params.id}`);
	let person = $state(null);
	let error = $state('');
	let pictureFailed = $state(false);

	$effect(() => {
		const p = path;
		person = peek(p) ?? null;
		error = '';
		pictureFailed = false;
		get(p)
			.then((data) => {
				if (p === path) person = data;
			})
			.catch((e) => {
				if (p === path) error = e.message;
			});
	});
</script>

<svelte:head><title>{person ? `${person.name} on Crossroads` : 'Crossroads'}</title></svelte:head>

{#if error}
	<p class="callout warn">{error}</p>
{:else if !person}
	<div class="ghost-head" role="status"><span class="visually-hidden">Loading their projects…</span></div>
{:else}
	<div class="stack-lg">
		<header class="profile-head">
			{#if person.slack_id && !pictureFailed}
				<img class="picture" src="https://cachet.dunkirk.sh/users/{person.slack_id}/r" alt="" onerror={() => (pictureFailed = true)} />
			{:else}
				<span class="picture initial" aria-hidden="true">{person.name.slice(0, 1)}</span>
			{/if}
			<div class="stack-sm who">
				<h1>{person.name}</h1>
				<p class="meta">
					{hours(person.approved_seconds)} approved · {person.projects.length} project{person.projects.length === 1 ? '' : 's'} · on Crossroads since {joined(person.joined_at)}
					{#if person.slack_id} · <a href={slackProfile(person.slack_id)} target="_blank" rel="noreferrer">Slack</a>{/if}
				</p>
			</div>
		</header>

		{#if person.mine}
			<p class="callout info small">This is your profile: anyone signed in to Crossroads with its link can see these postcards, and the stamps you've stuck on them. Not your ships, feedback or hours on Hackatime.</p>
		{/if}

		{#each person.projects as project (project.id)}
			<section class="stack-sm" aria-label={project.name}>
				<ProjectPostcard {project} status={STATUSES[project.status] ?? STATUSES.building} stamps={project.stamps} headingId="project-{project.id}" />
				{#if person.mine}
					<div class="row card-actions"><a class="btn ghost small" href="/projects/{project.id}">Open {project.name}</a></div>
				{:else if project.approved_seconds}
					<p class="small muted card-note">{hours(project.approved_seconds)} approved</p>
				{/if}
			</section>
		{:else}
			<p class="muted">{person.mine ? "You haven't made a project yet." : `${person.name} hasn't made a project yet.`}{#if person.mine} <a href="/projects/new">Start one</a>{/if}</p>
		{/each}

		<!-- The list of everyone is only for admins until it's opened up. -->
		{#if isAdmin()}<p class="small"><a href="/people">See everyone's projects</a></p>{/if}
	</div>
{/if}

<style>
	.profile-head { display: flex; align-items: center; gap: 24px; }
	.picture { flex: none; width: 112px; height: 112px; border-radius: 50%; object-fit: cover; box-shadow: 0 6px 18px rgb(0 0 0 / 0.45); }
	.picture.initial { display: grid; place-items: center; font-size: 56px; background: var(--navy-deep); color: var(--text); }
	.who { min-width: 0; }
	.who h1 { font-size: clamp(48px, 5vw, 80px); line-height: 1; overflow-wrap: anywhere; }
	.meta { font-size: 24px; }
	.card-actions { justify-content: flex-end; }
	.card-actions .btn.ghost { box-shadow: inset 0 0 0 2px var(--head); }
	.card-note { text-align: right; }
	.ghost-head { height: 112px; border-radius: var(--radius); background: rgb(240 232 215 / 0.14); }
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
	@media (max-width: 640px) {
		.profile-head { gap: 16px; }
		.picture { width: 76px; height: 76px; }
		.picture.initial { font-size: 40px; }
		.meta { font-size: 20px; }
	}
</style>
