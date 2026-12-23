<script>
	// Writing or changing a journal entry: a title, the writing (MarkdownEditor,
	// which takes pictures too), and how long it took. With a draftKey, a new
	// entry is kept in the browser as it's written, until it's saved.
	import { untrack } from 'svelte';
	import { api } from './api.js';
	import MarkdownEditor from './MarkdownEditor.svelte';

	// entry: { title, body, seconds } to start from, once.
	let { entry: entryProp = null, draftKey: draftKeyProp = null, busy = false, label, onsave, oncancel = null } = $props();
	const [entry, draftKey] = untrack(() => [entryProp, draftKeyProp]);
	const draft = draftKey && JSON.parse(localStorage.getItem(draftKey) ?? 'null');
	const id = $props.id();

	const MAX_HOURS = 10;
	let title = $state(entry?.title ?? draft?.title ?? '');
	let body = $state(entry?.body ?? draft?.body ?? '');
	let draftStatus = $state(draft ? 'Restored your draft.' : '');
	let h = $state(entry ? Math.floor(entry.seconds / 3600) : '');
	let m = $state(entry ? Math.round((entry.seconds % 3600) / 60) : '');
	let uploading = $state(0);
	let removed = $state([]); // pictures taken out, deleted once it's saved
	let error = $state('');

	const seconds = $derived((Number(h) || 0) * 3600 + (Number(m) || 0) * 60);

	// Half a second after the last change; not on opening, which would say
	// "saved" over "restored".
	let opening = true;
	$effect(() => {
		const saved = { title, body };
		if (!draftKey || opening) return void (opening = false);
		const timer = setTimeout(() => {
			if (saved.title || saved.body) localStorage.setItem(draftKey, JSON.stringify(saved));
			else localStorage.removeItem(draftKey);
			draftStatus = saved.title || saved.body ? 'Draft saved in this browser.' : '';
		}, 500);
		return () => clearTimeout(timer);
	});

	async function submit(e) {
		e.preventDefault();
		error = ''; // the server checks the entry and says what's wrong
		if (!(await onsave({ title, body, seconds }))) return;
		if (draftKey) localStorage.removeItem(draftKey);
		// Not one that's back in the writing. One that can't go (shipped work,
		// or not an upload of theirs) is already out of the entry, which is
		// what they asked for.
		for (const url of removed) if (!body.includes(url)) api('DELETE', '/uploads', { url }).catch(() => {});
	}
</script>

<form class="stack" onsubmit={submit}>
	<label class="field">
		<span>Title</span>
		<input required maxlength="200" bind:value={title} placeholder="Got the screen to work!" />
	</label>
	<div class="field">
		<span id="{id}-body">What you did, why, and what went wrong</span>
		<MarkdownEditor
			labelledby="{id}-body"
			bind:value={body}
			bind:uploading
			bind:removed
			onError={(message) => (error = message)}
			placeholder="Explain your decisions, not just your actions. Paste or drop screenshots and photos right in here{entry ? '' : ': a new entry needs at least one picture or video'}."
		/>
		{#if draftStatus}<small>{draftStatus}</small>{/if}
	</div>
	<fieldset class="row time">
		<legend>Time spent</legend>
		<!-- Ten hours is the most one entry can claim, so at ten there are no minutes. -->
		<label><input type="number" min="0" max={MAX_HOURS} bind:value={h} oninput={() => Number(h) >= MAX_HOURS && (m = 0)} aria-label="Hours" /> h</label>
		<label><input type="number" min="0" max="59" bind:value={m} disabled={Number(h) >= MAX_HOURS} aria-label="Minutes" /> min</label>
		<span class="small muted">At most {MAX_HOURS} hours per entry. Reviewers cut time that doesn't show in your project.</span>
	</fieldset>
	{#if error}<p class="callout warn small" role="alert">{error}</p>{/if}
	<div class="row actions">
		{#if oncancel}<button type="button" class="btn ghost" onclick={oncancel}>Cancel</button>{/if}
		<button class="btn primary" disabled={busy || uploading > 0}>{#if busy}<span class="spinner" aria-hidden="true"></span>Saving…{:else}{label}{/if}</button>
	</div>
</form>

<style>
	/* app.css stacks a fieldset's parts in a column and makes its legend a title. */
	.time { flex-direction: row; align-items: center; gap: 12px; }
	.time legend { float: left; margin: 0 8px 0 0; font-size: 30px; color: var(--muted); }
	.time input { width: 90px; padding: 8px 12px; }
	.actions { justify-content: flex-end; }
</style>
