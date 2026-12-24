<script>
	// On the review page: what sort of project it is, which reviewers can fix
	// (PATCH /review/projects/{id}; the maker sees a note saying what
	// changed), and its repo's main language as GitHub said when it shipped.
	// A quiet button moves a ship that's in the wrong queue to the other one,
	// until a ship of it has its final approval; then its type and category
	// are fixed (backend projectkind.TypeFixed), and a note says so.
	// Hardware projects have no category to pick: CAD is worked out from the
	// repo.
	import { api } from '#lib/api.js';
	import { PROJECT_CATEGORIES, CATEGORY_LABELS, timeSource, lockedNote } from '#lib/format.js';

	// hasJournal: the ship on the page claims journal entries, which stay on
	// the project if it moves to software.
	let { project, editable, hasJournal = false, onsaved } = $props();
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
	// Once a ship of it has its final approval (or it was hard-rejected), its type
	// and category are fixed for everyone.
	const fixed = $derived(!!project.type_fixed);
	const latest = $derived(project.submissions?.[0]);
	const waitingShip = $derived(latest && !['approved', 'rejected'].includes(latest.status) ? latest : null);
	// Software needs a category to ship, so moving there asks for one first.
	let picking = $state(false);
	let category = $state('');
	function move() {
		const hw = project.hardware;
		if (hw && !category) return (picking = true);
		const links = project.hackatime_projects ?? [];
		// Moved to hardware, it returns to the journal mode it chose, or its
		// maker picks one: only Lapse / Hackatime keeps its links counting.
		const locked = hw ? ''
			: !project.journal_mode ? ' Its maker picks how it tracks its time before shipping it again.'
			: project.journal_mode === 'hackatime' || !links.length ? '' : ` ${lockedNote(links)}`;
		const journal = hw && hasJournal ? ' Its journal stays on the project, read-only.' : '';
		const waiting = waitingShip ? ` Its ship in review moves to the ${other} queue and is still reviewed on ${timeSource(waitingShip)}.` : '';
		if (confirm(`Move the whole project to ${other}?${waiting} Its ships after this are ${other} ships. Its maker sees a note saying so, and can't move it back.${locked}${journal}`)) {
			save(hw ? { hardware: false, category } : { hardware: true }).then(() => !error && ((picking = false), (category = '')));
		}
	}
</script>

<div class="kind small">
	{#if project.hardware}
		<span>Hardware{#if project.category}{' · '}{CATEGORY_LABELS[project.category] ?? project.category}{/if}</span>
	{:else if editable && (!fixed || (!project.category && !project.resubmit_blocked))}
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
	{#if editable && !fixed}
		{#if picking}
			<label>
				<span class="visually-hidden">Its category as software</span>
				<select bind:value={category} disabled={busy}>
					<option value="" disabled>Its category as software</option>
					{#each Object.entries(PROJECT_CATEGORIES) as [key, label]}<option value={key}>{label}</option>{/each}
				</select>
			</label>
			<button class="link-btn move" disabled={busy || !category} onclick={move}>Move to software</button>
			<button class="link-btn move" disabled={busy} onclick={() => ((picking = false), (category = ''))}>Cancel</button>
		{:else}
			<button class="link-btn move" disabled={busy} title="If it's the wrong kind of project: moves the whole project, and this ship with it. They see a note saying so." onclick={move}>Move {waitingShip ? 'project and ship' : 'project'} to {other}</button>
		{/if}
	{:else if editable}
		<span class="muted fixed">{project.resubmit_blocked ? "It's hard-rejected" : 'A ship of it was approved'}, so its type{project.category || project.resubmit_blocked ? ' and category are' : ' is'} fixed.</span>
	{/if}
	{#if error}<span class="error" role="alert">{error}</span>{/if}
</div>

<style>
	.kind { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 12px; }
	.kind select { width: auto; padding: 2px 10px; font-size: 19px; }
	/* Quiet: it's for the odd ship in the wrong queue. */
	.move { color: var(--muted); font-size: 16px; opacity: 0.8; }
	.move:hover, .move:focus-visible { opacity: 1; }
	.move:disabled { opacity: 0.4; cursor: not-allowed; }
	.fixed { font-size: 16px; }
	.error { color: var(--warn); }
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
