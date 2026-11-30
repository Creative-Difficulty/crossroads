<script>
	// What HQ or an admin can do with a hard reject waiting for its check
	// (POST /review/submissions/{id}/hard-reject-check, backend/api/hardrejects.go):
	//   uphold   it takes effect: blocked, tickets taken back, owner told
	//   soften   it goes out as a soft reject instead
	//   requeue  back to the review queue, owner none the wiser
	// held: it's waiting to take effect. Not held, it took effect before
	// checks existed: softening lets the project back in, requeueing undoes it.
	import { api } from '#lib/api.js';

	// projectName and ownerName say whose project it is in the confirm.
	let { submissionId, projectName = 'this project', ownerName = 'its maker', held = true, forfeited = 0, compact = false, onchange } = $props();

	let asking = $state(false); // the note for requeueing is open
	let note = $state('');
	let restore = $state(true); // give back the tickets one that took effect took
	let busy = $state(null); // the verdict being sent
	let error = $state('');

	async function check(verdict) {
		// Upholding one that's waiting can't be undone from here: it blocks a
		// young maker's project, takes back their tickets and tells them.
		if (verdict === 'uphold' && held &&
			!confirm(`Agree with the hard reject of "${projectName}"?\n\n${ownerName} won't be able to ship it again, the tickets it earned are taken back, and they're told now. This can't be undone from here.`)) return;
		busy = verdict;
		error = '';
		try {
			await api('POST', `/review/submissions/${submissionId}/hard-reject-check`, {
				verdict,
				note: note.trim(),
				restore_stamps: !held && forfeited > 0 && restore
			});
			asking = false;
			note = '';
			await onchange?.();
		} catch (e) {
			error = e.message;
		} finally {
			busy = null;
		}
	}
</script>

<div class="hr-actions" class:compact>
	<div class="row">
		<button class="btn small primary" disabled={!!busy} onclick={() => check('uphold')}>{busy === 'uphold' ? 'Saving…' : 'Agree'}</button>
		<button class="btn small" disabled={!!busy} onclick={() => check('soften')}>{busy === 'soften' ? 'Saving…' : held ? 'Make it soft' : 'Let them ship again'}</button>
		<button class="btn small ghost" disabled={!!busy} aria-expanded={asking} onclick={() => (asking = !asking)}>Back to the queue</button>
	</div>
	<ul class="what-happens small muted">
		{#if held}
			<li><b>Agree:</b> the project can't be shipped again, its tickets are taken back, and the maker is told. The reviewer is paid for a full review.</li>
			<li><b>Make it soft:</b> the maker gets the reviewer's feedback and can fix it and ship again.</li>
			<li><b>Back to the queue:</b> someone reviews it again. The maker is told nothing.</li>
		{:else}
			<li><b>Agree:</b> it stays as it is. The reviewer is paid for a full review.</li>
			<li><b>Let them ship again</b> or <b>Back to the queue:</b> undoes it, and the maker is told.</li>
		{/if}
	</ul>
	{#if !held && forfeited > 0}
		<label class="check small"><input type="checkbox" bind:checked={restore} /> If undoing, give back the {forfeited} tickets it took</label>
	{/if}
	{#if asking}
		<form class="stack-sm" onsubmit={(e) => { e.preventDefault(); check('requeue'); }}>
			<label class="stack-sm small">
				<span>Why, for the reviewer who picks it up</span>
				<textarea rows="2" bind:value={note} required></textarea>
			</label>
			<div class="row"><button class="btn small" disabled={!!busy || !note.trim()}>{busy === 'requeue' ? 'Saving…' : 'Put it back in the queue'}</button></div>
		</form>
	{/if}
	{#if error}<p class="callout warn small" role="alert">{error}</p>{/if}
</div>

<style>
	.hr-actions { display: flex; flex-direction: column; gap: 8px; }
	.compact .row { flex-wrap: nowrap; }
	.what-happens { margin: 0; padding-left: 1.1em; display: grid; gap: 2px; max-width: 60ch; }
	.what-happens b { color: var(--text); font-weight: 600; }
	textarea { width: 100%; }
</style>
