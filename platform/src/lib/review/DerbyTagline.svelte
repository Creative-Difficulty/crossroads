<script>
	// A reviewer who's in the review derby writes the line under their name
	// on the board people pick from (DerbyPick.svelte), under the review
	// bonuses. Until they do, people see a stock one. GET /api/derby says
	// whether they're in it (my_tagline isn't null); PUT /api/derby/tagline
	// saves it.
	import { onMount } from 'svelte';
	import { api, get } from '#lib/api.js';

	const MAX = 60;
	let mine = $state(null); // null until it's known they're in the derby
	let draft = $state('');
	let saving = $state(false);
	let saved = $state(false);
	let error = $state('');

	onMount(() => {
		get('/derby')
			.then((d) => {
				mine = d.my_tagline;
				draft = mine ?? '';
			})
			.catch(() => {}); // the queue works without it
	});

	async function save() {
		error = '';
		saved = false;
		saving = true;
		try {
			const d = await api('PUT', '/derby/tagline', { tagline: draft });
			mine = d.my_tagline;
			draft = mine ?? '';
			saved = true;
		} catch (e) {
			error = e.message;
		} finally {
			saving = false;
		}
	}
</script>

{#if mine !== null}
	<form class="card compact tagline" onsubmit={(e) => { e.preventDefault(); save(); }}>
		<label class="field">
			<span>Your derby tagline <em>{draft.length}/{MAX}</em></span>
			<input bind:value={draft} maxlength={MAX} placeholder="in it to win it" oninput={() => (saved = false)} />
		</label>
		<div class="row">
			<span class="small muted">People see it under your name when they pick a reviewer for the week.{#if !mine} You haven't written one, so they see a stock one.{/if}</span>
			<span class="spacer"></span>
			{#if error}<span class="small error" role="alert">{error}</span>{/if}
			{#if saved}<span class="small muted" role="status">Saved</span>{/if}
			<button class="btn small" disabled={saving || draft.trim() === mine}>{saving ? 'Saving…' : 'Save'}</button>
		</div>
	</form>
{/if}

<style>
	.tagline { display: flex; flex-direction: column; gap: 10px; }
	.row { align-items: center; }
	.spacer { flex: 1; }
	.error { color: var(--warn); }
</style>
