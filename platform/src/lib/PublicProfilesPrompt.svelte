<script>
	// Tells everyone once that profiles are public now, with the chance to
	// change their name first. Nobody else sees their profile until they go
	// ahead (POST /me/profile-public), so it can't be closed without an
	// answer; it comes back next time until they do.
	import { api } from './api.js';
	import { event } from './analytics.js';
	import { session, refresh } from './session.svelte.js';

	let dialog;
	let saving = $state(false);
	let error = $state('');
	let draft = $state('');
	let shown = ''; // the name people would see now

	// The name profiles show: the one they chose, or else the first of their
	// Hack Club name (as the top bar and backend/api/people.go do).
	const publicName = (me) => (me.name_customized ? me.name : me.name.replace(/\s*\(dev\)$/, '').trim().split(/\s+/)[0]);

	$effect(() => {
		if (session.me && session.me.profile_public === false && !dialog.open) {
			shown = publicName(session.me);
			draft = shown;
			dialog.showModal();
		}
	});

	async function goPublic() {
		error = '';
		saving = true;
		try {
			const name = draft.trim();
			if (name !== shown) await api('PATCH', '/me', { name });
			await api('POST', '/me/profile-public');
			event('Profile Made Public');
			await refresh();
			dialog.close();
		} catch (e) {
			error = e.message;
		} finally {
			saving = false;
		}
	}
</script>

<dialog class="prompt" bind:this={dialog} oncancel={(e) => e.preventDefault()} aria-labelledby="profiles-title">
	<form class="stack" onsubmit={(e) => { e.preventDefault(); goPublic(); }}>
		<h2 id="profiles-title">Crossroads now has public profiles!</h2>
		<p>You can customize yours, show off your stamp collection, and display your projects.</p>
		<p>Your profile isn't public yet. If you want to change your name before it goes public, do so now!</p>
		<label class="field">
			<span>Your name</span>
			<input bind:value={draft} maxlength="50" required autocomplete="nickname" />
		</label>
		<p class="small muted">This is the name everyone will see.</p>
		{#if error}<p class="callout warn small" role="alert">{error}</p>{/if}
		<div class="row actions">
			<span class="spacer"></span>
			<button class="btn primary" disabled={saving || !draft.trim()}>{saving ? 'Saving…' : 'Go public'}</button>
		</div>
	</form>
</dialog>

<style>
	.prompt {
		width: min(560px, calc(100vw - 32px));
		padding: 24px 28px;
		color: var(--text);
		background: var(--row-bg);
		border: 0;
		border-radius: var(--radius);
		box-shadow: 0 24px 60px rgb(0 0 0 / 0.6);
		font-family: 'Crimson Pro', Georgia, serif;
	}
	.prompt::backdrop { background: rgb(0 0 0 / 0.7); }
	.prompt h2 { font-size: 36px; }
	.prompt p { margin: 0; }
	.actions { align-items: center; }
	.spacer { flex: 1; }
</style>
