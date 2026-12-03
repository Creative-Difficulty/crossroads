<script>
	// On the review page: what sort of project it is, which reviewers can fix
	// (PATCH /review/projects/{id}; the maker sees a note saying what
	// changed), and its repo's main language as GitHub said when it shipped.
	// A quiet button moves a ship that's in the wrong queue to the other one.
	// Hardware projects have no category to pick: CAD is worked out from the
	// repo.
	import { api } from '#lib/api.js';
	import { PROJECT_CATEGORIES, CATEGORY_LABELS } from '#lib/format.js';

	let { project, editable, onsaved } = $props();
	let busy = $state(false);
	let error = $state('');

	async function save(body, undo) {
		busy = true;
		error = '';
		try {
			await api('PATCH', `/review/projects/${project.id}`, body);
			await onsaved?.();
		} catch (err) {
			error = err.message;
			undo?.();
		} finally {
			busy = false;
		}
	}
	function change(e) {
		const select = e.currentTarget;
		save({ category: select.value }, () => (select.value = project.category ?? ''));
	}
	const other = $derived(project.hardware ? 'software' : 'hardware');
	function move() {
		if (confirm(`Move this ship to the ${other} queue? Its maker sees a note saying so.`)) save({ hardware: !project.hardware });
	}
</script>

<div class="kind small">
	{#if project.hardware}
		<span>Hardware{#if project.category}{' · '}{CATEGORY_LABELS[project.category] ?? project.category}{/if}</span>
	{:else if editable}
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
	{#if editable}
		<button class="link-btn move" disabled={busy} title="If it's in the wrong queue. They see a note saying so." onclick={move}>Move to {other}</button>
	{/if}
	{#if error}<span class="error" role="alert">{error}</span>{/if}
</div>

<style>
	.kind { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 12px; }
	.kind select { width: auto; padding: 2px 10px; font-size: 19px; }
	/* Quiet: it's for the odd ship in the wrong queue. */
	.move { color: var(--muted); font-size: 16px; opacity: 0.8; }
	.move:hover, .move:focus-visible { opacity: 1; }
	.error { color: var(--warn); }
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
