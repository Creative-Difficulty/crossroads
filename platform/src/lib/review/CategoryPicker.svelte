<script>
	// On the review page: what sort of project it is, which reviewers can fix
	// (PATCH /review/projects/{id}; the maker sees a note saying what
	// changed), and its repo's main language as GitHub said when it shipped.
	import { api } from '#lib/api.js';
	import { PROJECT_CATEGORIES } from '#lib/format.js';

	let { project, editable, onsaved } = $props();
	let busy = $state(false);
	let error = $state('');

	async function change(e) {
		const select = e.currentTarget;
		busy = true;
		error = '';
		try {
			await api('PATCH', `/review/projects/${project.id}`, { category: select.value });
			await onsaved?.();
		} catch (err) {
			error = err.message;
			select.value = project.category ?? '';
		} finally {
			busy = false;
		}
	}
</script>

<div class="kind small">
	{#if editable}
		<label title="Fix the category if it's wrong. They see a note saying what you changed.">
			<span class="visually-hidden">Category</span>
			<select value={project.category ?? ''} disabled={busy} onchange={change}>
				{#if !project.category}<option value="" disabled>No category</option>{/if}
				{#each Object.entries(PROJECT_CATEGORIES) as [key, label]}<option value={key}>{label}</option>{/each}
			</select>
		</label>
	{:else}
		<span>{project.category ? PROJECT_CATEGORIES[project.category] : 'No category'}</span>
	{/if}
	<span class="muted" title="Its repo's main language, as GitHub said when it shipped">{project.repo_language ?? 'Language unknown'}</span>
	{#if error}<span class="error" role="alert">{error}</span>{/if}
</div>

<style>
	.kind { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 12px; }
	.kind select { width: auto; padding: 2px 10px; font-size: 19px; }
	.error { color: var(--warn); }
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
