<script>
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import { get } from '#lib/api.js';
	import ProjectForm from '#lib/ProjectForm.svelte';

	let project = $state(null);
	let error = $state('');
	onMount(async () => {
		try {
			project = await get(`/projects/${page.params.id}`);
		} catch (e) {
			error = e.message;
		}
	});
</script>

{#if error}
	<p class="callout warn">{error}</p>
{:else if project?.resubmit_blocked}
	<p class="callout warn">This project was rejected and can't be shipped again, so it can't be changed. If you think that's a mistake, ask an organizer. <a href="/projects/{project.id}">Back to the project</a></p>
{:else if project}
	<ProjectForm {project} />
{:else}
	<p class="muted">Loading…</p>
{/if}
