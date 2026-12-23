<script>
	// Tells makers whose hardware projects tracked on Hackatime before journals
	// (legacy_hackatime_cutoff, see INTERNALS.md "Project kinds") what changed for
	// them, once. Nothing to answer, so it's only remembered in this browser.
	// Each one's page says how much of that time is left, which asks Hackatime.
	import { get } from './api.js';
	import { session } from './session.svelte.js';
	import { hours } from './format.js';

	let dialog;
	let projects = $state([]);
	let asked = 0; // the user whose projects were looked at

	const key = (id) => `crossroads.hardware-journals-notice.${id}`;
	function seen(id) {
		try {
			return localStorage.getItem(key(id)) !== null;
		} catch {
			return false;
		}
	}

	$effect(() => {
		const me = session.me;
		// After the public profiles and landing page prompts, not on top of them.
		if (!me || !me.profile_public || me.on_landing_page === null || asked === me.id || seen(me.id)) return;
		asked = me.id;
		show(me.id).catch(() => {}); // it can say so next time
	});

	async function show(id) {
		const mine = (await get('/projects')).filter((p) => p.legacy_hackatime_cutoff);
		projects = await Promise.all(mine.map((p) => get(`/projects/${p.id}`)));
		// Never on top of another prompt: it waits for a later visit.
		if (projects.length && session.me?.id === id && !document.querySelector('dialog[open]')) dialog.showModal();
	}

	function close() {
		try {
			localStorage.setItem(key(asked), new Date().toISOString());
		} catch {
			// it shows again next time, which is fine
		}
	}

	// The cutoff as a date, without the time of day the migration ran.
	const day = (iso) => new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
	const onGitHub = (p) => /^https:\/\/(www\.)?github\.com\/[^/]+\/[^/]+/i.test(p.repo_url ?? '');
</script>

<dialog class="prompt" bind:this={dialog} onclose={close} aria-labelledby="journals-title" aria-describedby="journals-about">
	<form method="dialog">
		<div class="body stack">
			<h2 id="journals-title">Your hardware projects now track time in a JOURNAL.md</h2>
			<div class="stack" id="journals-about">
				<p>
					Hackatime doesn't count for your existing hardware projects anymore. Their time comes from a JOURNAL.md instead: a file in the main folder of your public
					GitHub repo where you write down what you did and how long it took. Reviewers read it and set your hours.
					<a href="/guides/hardware/journaling" onclick={() => dialog.close()}>How to write good journal entries</a>
				</p>
				<p>
					New hardware projects can keep their journal on Crossroads or track time with Lapse / Hackatime instead, but the ones you already have stay on JOURNAL.md.
					<a href="/guides/hardware/getting-started" onclick={() => dialog.close()}>How hardware works on Crossroads</a>
				</p>
			</div>
			<ul class="projects">
				{#each projects as p (p.id)}
					<li class="stack-sm">
						<a class="name" href="/projects/{p.id}" onclick={() => dialog.close()}>{p.name}</a>
						{#if p.legacy_hackatime_seconds}
							<span>Its {hours(p.legacy_hackatime_seconds)} on Hackatime from before {day(p.legacy_hackatime_cutoff)} counts once, on its next ship. After it, Hackatime doesn't count on it.</span>
						{/if}
						{#if !onGitHub(p)}<span class="muted">It needs a public GitHub repo for its JOURNAL.md first.</span>{/if}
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
			<button class="btn primary" autofocus>Got it</button>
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
