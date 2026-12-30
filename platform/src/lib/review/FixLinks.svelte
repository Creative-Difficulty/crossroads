<script>
	// On the review page: fix a project's demo link, screenshot, or (for HQ)
	// the maker's legal name instead of rejecting it for a wrong detail.
	// Demo link and screenshot changes show as a note on the project; legal
	// name corrections are only for Unified and fulfilment.
	import { api } from '#lib/api.js';
	import ImageDrop from '#lib/ImageDrop.svelte';

	let { project, user = null, canEditName = false, onsaved } = $props();

	let dialog;
	let demo = $state('');
	let shot = $state('');
	let first = $state('');
	let last = $state('');
	let busy = $state(false);
	let error = $state('');

	function start() {
		demo = project.demo_url ?? '';
		shot = project.screenshot_url ?? '';
		first = user?.first_name ?? '';
		last = user?.last_name ?? '';
		error = '';
		dialog.showModal();
	}

	async function save(e, resetName = false) {
		e?.preventDefault();
		busy = true;
		error = '';
		try {
			const payload = { demo_url: demo, screenshot_url: shot };
			if (canEditName && user) {
				if (resetName) {
					payload.reset_legal_name = true;
				} else {
					const trimmedFirst = first.trim();
					const trimmedLast = last.trim();
					const changed = trimmedFirst !== (user.first_name ?? '').trim() || trimmedLast !== (user.last_name ?? '').trim();
					if (changed) {
						if (!trimmedFirst || !trimmedLast) throw new Error('First and last name are both needed for the Unified YSWS DB.');
						payload.first_name = trimmedFirst;
						payload.last_name = trimmedLast;
					}
				}
			}
			await api('PATCH', `/review/projects/${project.id}`, payload);
			dialog.close();
			await onsaved?.();
		} catch (err) {
			error = err.message;
		} finally {
			busy = false;
		}
	}
</script>

<button class="link-btn small" onclick={start} title={canEditName ? 'Change the demo link, screenshot, or legal name instead of rejecting for it' : 'Change the demo link or screenshot instead of rejecting for it'}>Fix details</button>
<dialog class="fix-dialog" bind:this={dialog} aria-labelledby="fix-title">
	<form class="fix stack-sm" onsubmit={save}>
		<h2 id="fix-title">Fix {project.name}'s details</h2>
		{#if canEditName}
			<div class="grid-halves">
				<label class="field">
					<span>First name</span>
					<input type="text" bind:value={first} maxlength="50" />
				</label>
				<label class="field">
					<span>Last name</span>
					<input type="text" bind:value={last} maxlength="50" />
				</label>
			</div>
			<p class="small muted">Their legal name for the Unified YSWS DB and fulfilment. Hack Club Auth sign-ins keep a correction.</p>
			{#if user?.legal_name_customized}
				<div class="row">
					<button type="button" class="btn small ghost" disabled={busy} onclick={() => save(null, true)} title="Undo the correction and use the names Hack Club Auth last sent">Use Hack Club Auth name</button>
				</div>
			{/if}
		{/if}
		<label class="field">
			<span>Demo link</span>
			<input type="url" bind:value={demo} required placeholder="https://" />
			<small>Something they can try: a site, a release, itch.io.</small>
		</label>
		<div class="field">
			<span>Screenshot</span>
			<ImageDrop bind:value={shot} id="fix-screenshot" label="Drop a screenshot of it working" />
			<input type="url" bind:value={shot} required placeholder="or a link: https://" aria-label="Screenshot link" />
		</div>
		<p class="small muted">Demo link and screenshot changes show as a note on their project.</p>
		{#if error}<p class="callout warn small" role="alert">{error}</p>{/if}
		<div class="row">
			<button class="btn small primary" disabled={busy}>{busy ? 'Saving…' : 'Save'}</button>
			<button type="button" class="btn small ghost" onclick={() => dialog.close()}>Cancel</button>
		</div>
	</form>
</dialog>

<style>
	.fix-dialog {
		width: min(520px, calc(100vw - 32px));
		padding: 24px 28px;
		color: var(--text);
		background: var(--row-bg);
		border: 0;
		border-radius: var(--radius);
		box-shadow: 0 24px 60px rgb(0 0 0 / 0.6);
		font-family: 'Crimson Pro', Georgia, serif;
	}
	.fix-dialog::backdrop { background: rgb(0 0 0 / 0.7); }
	.fix-dialog h2 { font-size: 30px; margin: 0; }
	.fix-dialog p { margin: 0; }
</style>
