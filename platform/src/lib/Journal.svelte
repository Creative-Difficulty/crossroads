<script>
	// A hardware project's journal (backend api/journals.go): each entry says
	// how long it took, and a ship claims every entry no ship has yet. Only a
	// hardware project with its journal on Crossroads writes them; elsewhere
	// they're shown read-only.
	import { api } from './api.js';
	import { hours } from './format.js';
	import JournalEditor from './JournalEditor.svelte';
	import JournalEntry from './JournalEntry.svelte';

	// onchange reloads the project, whose journal this shows.
	// editing says whether an entry already in it is being changed.
	let { project, onchange, editing = $bindable(false) } = $props();

	// The one editor that's open: 'new', or the id of the entry being edited.
	// One at a time, so saving can't take unsaved writing in another with it.
	let open = $state(null);
	$effect(() => {
		editing = !!open && open !== 'new';
	});
	let deletingId = $state(null);
	let deleteError = $state(null); // { id, message }

	const base = $derived(`/projects/${project.id}/journal`);
	const entries = $derived([...(project.journal ?? [])].reverse()); // newest first
	const total = $derived((project.journal ?? []).reduce((t, e) => t + e.seconds, 0));
	const keepsJournal = $derived(project.hardware && project.journal_mode === 'crossroads');
	// A hard reject closes it; another kind keeps it read-only.
	const locked = $derived(project.resubmit_blocked || !keepsJournal);

	async function add(entry) {
		// The first entry fixes its journal on Crossroads, and commits it to
		// hardware, as far as its maker goes.
		const fixes = [!project.journal_mode_fixed && 'its time comes from your journal on Crossroads for good', !project.kind_locked && 'only a reviewer can move it to software'].filter(Boolean);
		const work = entry.seconds && /!\[|<(img|video)\b/i.test(entry.body); // without time and a picture, it's refused
		if (work && !entries.length && fixes.length && !confirm(`Once this project has a journal entry, ${fixes.join(', and ')}. Save it?`)) return false;
		await api('POST', base, entry);
		await onchange();
		open = null;
	}
	async function save(id, entry) {
		await api('PATCH', `${base}/${id}`, entry);
		await onchange();
		open = null;
	}
	async function remove(entry) {
		if (!confirm(`Delete "${entry.title}"? This can't be undone.`)) return;
		deletingId = entry.id;
		deleteError = null;
		try {
			await api('DELETE', `${base}/${entry.id}`);
			await onchange();
		} catch (e) {
			deleteError = { id: entry.id, message: e.message };
			await onchange(); // it may be gone already
		} finally {
			deletingId = null;
		}
	}
</script>

<section class="panel journal">
	<div class="panel-head">Journal</div>
	<div class="panel-body">
		{#if !project.hardware}
			<p class="small">This is a software project now, so its time comes from Hackatime. Its journal from when it was a hardware project stays here, read-only, and entries that aren't shipped don't count.</p>
		{:else if project.journal_md}
			<p class="small">JOURNAL.md mode is on, so journal entries on Crossroads are off for this project.</p>
		{:else}
			{#if !project.resubmit_blocked}<p class="small">
				Your time on this project comes from this journal. Write an entry every time you work on it: what you did, why, what went wrong, with lots of pictures.
				<a href="/guides/hardware/journaling">How to write good journal entries</a>
			</p>{/if}
			<div class="row totals">
				<span class="badge">{hours(total)} journaled</span>
				{#if project.unsubmitted_seconds}<span class="badge info">{hours(project.unsubmitted_seconds)} not shipped yet</span>{/if}
			</div>
			{#if open === 'new' && !locked}
				<JournalEditor label="Add entry" draftKey="journal-draft-{project.id}" onsave={add} oncancel={() => (open = null)} />
			{:else if !locked}
				<div class="row"><button class="btn primary" disabled={!!open} onclick={() => (open = 'new')}>Write an entry</button></div>
			{/if}
		{/if}

		{#if keepsJournal || entries.length}
		{#each entries as entry (entry.id)}
			{#if open === entry.id}
				<div class="editing"><JournalEditor {entry} label="Save" draftKey="journal-draft-{project.id}-{entry.id}" onsave={(changed) => save(entry.id, changed)} oncancel={() => (open = null)} /></div>
			{:else}
				<JournalEntry {entry} shipped={entry.claimed}>
					{#if !entry.claimed && !locked}
						<div class="row entry-actions">
							<button class="link-btn small" aria-label="Edit “{entry.title}”" disabled={!!open} onclick={() => ((open = entry.id), (deleteError = null))}>Edit</button>
							<button class="link-btn small danger" aria-label="Delete “{entry.title}”" disabled={!!open || !!deletingId} onclick={() => remove(entry)}>{#if deletingId === entry.id}<span class="spinner" aria-hidden="true"></span>Deleting…{:else}Delete{/if}</button>
						</div>
						{#if deleteError?.id === entry.id}<p class="callout warn small" role="alert">{deleteError.message}</p>{/if}
					{/if}
				</JournalEntry>
			{/if}
		{:else}
			<p class="small muted">No entries yet.</p>
		{/each}
		{/if}
	</div>
</section>

<style>
	.totals { gap: 8px; }
	/* An entry being edited sits where the entry was, on the same rule. */
	.editing { padding-top: 28px; border-top: 1px solid rgb(255 255 255 / 0.15); }
	.entry-actions { justify-content: flex-end; gap: 16px; }
	.danger { color: var(--danger); }
</style>
