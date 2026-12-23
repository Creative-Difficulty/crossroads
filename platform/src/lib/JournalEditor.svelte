<script>
	// Writing or changing a journal entry: a title, the writing (MarkdownEditor,
	// which takes pictures too), and how long it took. It's kept in
	// the browser under draftKey as it's written, until it's saved; changes to
	// an entry are dropped on Cancel too.
	import { untrack } from 'svelte';
	import { api } from './api.js';
	import MarkdownEditor from './MarkdownEditor.svelte';

	// entry: { title, body, seconds } to start from, once.
	// onsave saves it: false if they didn't go through with it, and it throws
	// what's wrong.
	let { entry: entryProp = null, draftKey: draftKeyProp, label, onsave, oncancel = null } = $props();
	const [entry, draftKey] = untrack(() => [entryProp, draftKeyProp]);
	const draft = JSON.parse(localStorage.getItem(draftKey) ?? 'null');
	const id = $props.id();

	const MAX_HOURS = 10;
	let title = $state(draft?.title ?? entry?.title ?? '');
	let body = $state(draft?.body ?? entry?.body ?? '');
	let draftStatus = $state(draft ? 'Restored your draft.' : '');
	let h = $state(draft?.h ?? (entry ? Math.floor(entry.seconds / 3600) : ''));
	let m = $state(draft?.m ?? (entry ? Math.round((entry.seconds % 3600) / 60) : ''));
	let uploading = $state(0);
	let removed = $state([]); // pictures taken out, deleted once it's saved
	let busy = $state(false);
	let error = $state('');

	const seconds = $derived((Number(h) || 0) * 3600 + (Number(m) || 0) * 60);

	// Not on opening, which would say "saved" over "restored".
	let opening = true;
	$effect(() => {
		// A file still uploading isn't in the draft: it couldn't finish.
		const saved = { title, body: body.replace(/<!-- Uploading .*? -->\n?/g, ''), h, m };
		if (opening) return void (opening = false);
		if (saved.title || saved.body) localStorage.setItem(draftKey, JSON.stringify(saved));
		else localStorage.removeItem(draftKey);
		draftStatus = saved.title || saved.body ? 'Draft saved in this browser.' : '';
	});

	function cancel() {
		if (entry) localStorage.removeItem(draftKey);
		oncancel();
	}

	async function submit(e) {
		e.preventDefault();
		error = ''; // the server checks the entry and says what's wrong
		busy = true;
		try {
			if ((await onsave({ title, body, seconds })) === false) return;
		} catch (err) {
			error = err.message;
			return;
		} finally {
			busy = false;
		}
		localStorage.removeItem(draftKey);
		// Not one that's back in the writing. One that can't go (shipped work,
		// or not an upload of theirs) is already out of the entry, which is
		// what they asked for.
		for (const url of removed) if (!body.includes(url)) api('DELETE', '/uploads', { url }).catch(() => {});
	}
</script>

<!-- Nothing can be typed while it saves: it would be lost. -->
<form class="stack" onsubmit={submit}>
	<label class="field" inert={busy}>
		<span>Title</span>
		<input required bind:value={title} placeholder="Got the screen to work!" />
	</label>
	<div class="field" inert={busy}>
		<span id="{id}-body">What you did, why, and what went wrong</span>
		<MarkdownEditor
			labelledby="{id}-body"
			bind:value={body}
			bind:uploading
			bind:removed
			onError={(message) => (error = message)}
			placeholder="Explain your decisions, not just your actions. Paste or drop screenshots and photos right in here: an entry needs at least one picture or video."
		/>
		{#if draftStatus}<small>{draftStatus}</small>{/if}
	</div>
	<fieldset class="row time" inert={busy}>
		<legend>Time spent</legend>
		<!-- Ten hours is the most one entry can claim, so at ten there are no minutes. -->
		<label><input type="number" min="0" max={MAX_HOURS} bind:value={h} oninput={() => Number(h) >= MAX_HOURS && (m = 0)} aria-label="Hours" /> h</label>
		<label><input type="number" min="0" max="59" bind:value={m} disabled={Number(h) >= MAX_HOURS} aria-label="Minutes" /> min</label>
		<span class="small muted">At most {MAX_HOURS} hours per entry. Reviewers cut time that doesn't show in your project.</span>
	</fieldset>
	{#if error}<p class="callout warn small" role="alert">{error}</p>{/if}
	<div class="row actions">
		{#if oncancel}<button type="button" class="btn ghost" onclick={cancel}>Cancel</button>{/if}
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
