<script>
	// Tells makers of hardware projects from before journals to pick how each
	// tracks its time on its page (INTERNALS.md, "Project kinds"). It's back on
	// the next page until they press Got it or one of the projects, which this
	// browser remembers. Not on the guides, which it links to.
	import { page } from '$app/state';
	import { get } from './api.js';
	import { session } from './session.svelte.js';
	import { inReview } from './format.js';

	let dialog;
	let projects = $state([]);
	let nothing = 0; // the user who has none to pick for

	const key = (id) => `crossroads.hardware-journals-notice.${id}`;
	function seen(id) {
		try {
			return localStorage.getItem(key(id)) !== null;
		} catch {
			return false;
		}
	}

	const reading = $derived(page.url.pathname.startsWith('/guides'));

	$effect(() => {
		const me = session.me;
		page.url.pathname; // again on every page
		if (reading) return void dialog.close();
		// After the public profiles and landing page prompts, not on top of them.
		if (!me || !me.profile_public || me.on_landing_page === null || nothing === me.id || seen(me.id)) return;
		show(me.id).catch(() => {}); // it can say so next time
	});

	async function show(id) {
		projects = (await get('/projects')).filter((p) => p.hardware && !p.journal_mode && !p.moved_by_reviewer_at && !p.resubmit_blocked);
		if (!projects.length) nothing = id;
		// Never on top of another prompt: it waits for a later page.
		else if (session.me?.id === id && !reading && !seen(id) && !document.querySelector('dialog[open]')) dialog.showModal();
	}

	function answered() {
		dialog.close();
		try {
			localStorage.setItem(key(session.me.id), new Date().toISOString());
		} catch {
			// it shows again next time, which is fine
		}
	}
</script>

<dialog class="prompt" bind:this={dialog} aria-labelledby="journals-title" aria-describedby="journals-about">
	<form method="dialog">
		<div class="body stack">
			<h2 id="journals-title">Pick how your hardware projects track time</h2>
			<div class="stack" id="journals-about">
				<p>
					Hardware projects can track time in three ways now: a journal on Crossroads, Lapse / Hackatime, or a JOURNAL.md in your repo. Pick one on each project's page before you ship it again.
					<a href="/guides/hardware/getting-started" onclick={() => dialog.close()}>How hardware works on Crossroads</a>
				</p>
				<p>If you tracked a project on Hackatime, its page says what each choice means for that time.</p>
			</div>
			<ul class="projects">
				{#each projects as p (p.id)}
					<li class="stack-sm">
						<a class="name" href="/projects/{p.id}" onclick={answered}>{p.name}</a>
						{#if inReview(p.submissions[0]?.status)}<span class="muted">It's in review, so you can pick once that's done.</span>{/if}
					</li>
				{/each}
			</ul>
			<p class="callout info small">
				Before you ship, your repo needs everything someone would need to build it: CAD, PCB files and firmware, a bill of materials and a README.
				<a href="/guides/hardware/shipping-design" onclick={() => dialog.close()}>What a hardware ship needs</a>
			</p>
		</div>
		<div class="row actions">
			<!-- svelte-ignore a11y_autofocus -->
			<button type="button" class="btn primary" autofocus onclick={answered}>Got it</button>
		</div>
	</form>
</dialog>

<style>
	.prompt {
		width: min(560px, calc(100vw - 32px));
		max-height: calc(100dvh - 32px);
		padding: 0;
		overflow: hidden;
		color: var(--text);
		background: var(--row-bg);
		border: 0;
		border-radius: var(--radius);
		box-shadow: 0 24px 60px rgb(0 0 0 / 0.6);
		font-family: 'Crimson Pro', Georgia, serif;
	}
	/* The text scrolls; Got it stays in view. */
	.prompt form { display: flex; flex-direction: column; max-height: calc(100dvh - 32px); }
	.body { padding: 24px 28px 8px; overflow-y: auto; }
	.prompt::backdrop { background: rgb(0 0 0 / 0.7); }
	.prompt h2 { font-size: 36px; line-height: 1.1; }
	.prompt p { margin: 0; }
	.projects {
		display: flex;
		flex-direction: column;
		gap: 12px;
		margin: 0;
		padding: 12px 16px;
		list-style: none;
		background: rgb(0 0 0 / 0.25);
		border-radius: var(--radius);
	}
	.projects li { line-height: 1.35; }
	.name { font-weight: 600; }
	.actions { justify-content: flex-end; padding: 12px 28px 20px; }
	@media (max-width: 480px) {
		.body { padding: 20px 20px 8px; }
		.actions { padding: 12px 20px 16px; }
		.prompt h2 { font-size: 30px; }
	}
</style>
