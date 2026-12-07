<script>
	// A project as a postcard: the screenshot on the left, the name,
	// description and links written on the right, its status as a postmark,
	// and the special stamps stuck on it. The project's own page draws it with
	// its stamps movable (editable); profiles draw it as other people see it.
	//
	// The stamps sit at x and y, 0-1 across and down the card, so they're in
	// the same places at any size.
	import { effectShort, PROJECT_CATEGORIES } from './format.js';

	let {
		project, // name, description, demo_url, repo_url, screenshot_url, category, hardware
		status, // { label, tone }, for the postmark
		stamps = [],
		heading = 'h2',
		headingId = undefined,
		// The owner's page: stamps can be dragged and moved with the arrow keys.
		editable = false,
		onstampdown = undefined, // (stamp, pointer event)
		onstampkey = undefined, // (stamp, key event)
		// While a stamp is dragged out of the box: over the page, and over the card.
		receiving = false,
		over = false,
		board = $bindable() // the card, for working out where a stamp lands
	} = $props();

	// A link as it's written on the card: no https:// or trailing slash.
	const shortUrl = (url) => url.replace(/^https?:\/\//, '').replace(/\/$/, '');
	let shotFailed = $state(false);
</script>

<article class="project-card" bind:this={board} class:receiving class:over aria-labelledby={headingId}>
	<div class="picture">
		{#if project.screenshot_url && !shotFailed}
			<img class="photo" src={project.screenshot_url} alt="Screenshot of {project.name}" onerror={() => (shotFailed = true)} />
		{:else}
			<div class="photo empty"><span>{project.screenshot_url ? "The screenshot didn't load." : 'No screenshot yet.'}</span></div>
		{/if}
	</div>
	<div class="writing">
		<span class="status-mark {status.tone}">Crossroads<br />{status.label}</span>
		<svelte:element this={heading} id={headingId} class="name">{project.name}</svelte:element>
		<p class="message">{project.description || 'No description yet.'}</p>
		<div class="line">
			<span class="label">Demo</span>
			{#if project.demo_url}<a href={project.demo_url} target="_blank" rel="noreferrer">{shortUrl(project.demo_url)}</a>{:else}<span class="none">Not added yet</span>{/if}
		</div>
		<div class="line">
			<span class="label">Repo</span>
			{#if project.repo_url}<a href={project.repo_url} target="_blank" rel="noreferrer">{shortUrl(project.repo_url)}</a>{:else}<span class="none">Not added yet</span>{/if}
		</div>
		<div class="line">
			<span class="label">Category</span>
			{#if project.hardware}<span>Hardware</span>{:else if project.category}<span>{PROJECT_CATEGORIES[project.category]}</span>{:else}<span class="none">Not picked yet</span>{/if}
		</div>
	</div>
	<!-- Special stamps stuck on the project. -->
	{#each stamps as st (st.id)}
		{#if editable}
			<button
				type="button"
				class="placed"
				style="left: {st.x * 100}%; top: {st.y * 100}%; rotate: {st.rotation}deg"
				onpointerdown={(e) => onstampdown?.(st, e)}
				onkeydown={(e) => onstampkey?.(st, e)}
				aria-label="{st.type.name} stamp ({effectShort(st.type.effect)}). Use the arrow keys to move it."
				title="{st.type.name}: {effectShort(st.type.effect)}"
			>{#if st.type.image_url}<img src={st.type.image_url} alt="" draggable="false" />{:else}<span class="blank">{st.type.name}</span>{/if}</button>
		{:else}
			<span class="placed" style="left: {st.x * 100}%; top: {st.y * 100}%; rotate: {st.rotation}deg" title="{st.type.name}: {effectShort(st.type.effect)}">
				{#if st.type.image_url}<img src={st.type.image_url} alt="{st.type.name} stamp" />{:else}<span class="blank">{st.type.name}</span>{/if}
			</span>
		{/if}
	{/each}
</article>

<style>
	/* Cream card stock, the same as the ship postcards on the project's page. */
	.project-card {
		--paper: #efe9dc;
		--ink: #2b2522;
		--ink-soft: #5c524c;
		--rule: rgb(43 37 34 / 0.32);
		--mark: #2f4566;
		position: relative;
		display: grid;
		grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
		grid-template-rows: minmax(0, 1fr);
		/* The same shape as the edit postcard, whatever the screenshot's shape:
		   min-height 0 stops a tall screenshot from stretching it. */
		aspect-ratio: var(--postcard-ratio);
		min-height: 0;
		gap: 28px 32px;
		padding: 28px 32px 32px;
		color: var(--ink);
		text-shadow: none;
		background: linear-gradient(rgb(239 233 220 / 0.94), rgb(239 233 220 / 0.94)), var(--leak);
		border-radius: 6px;
		box-shadow: 0 2px 4px rgb(0 0 0 / 0.3), 0 18px 40px rgb(0 0 0 / 0.5);
	}
	.project-card.receiving { outline: 3px dashed var(--ink-soft); outline-offset: 6px; }
	.project-card.over { outline: 3px solid var(--text); outline-offset: 6px; }
	.picture { display: flex; align-items: center; justify-content: center; min-height: 0; }
	/* The screenshot, printed on the card with a white border. The border
	   hugs the picture, so its holder takes the screenshot's shape and the
	   card keeps its own. */
	.photo {
		display: block;
		width: auto;
		height: auto;
		max-width: 100%;
		max-height: 100%;
		border: 10px solid #fbf8f1;
		box-shadow: 0 1px 3px rgb(0 0 0 / 0.25);
	}
	.photo.empty { display: grid; place-items: center; width: 100%; aspect-ratio: 4 / 3; background: var(--navy-deep); color: rgb(255 255 255 / 0.8); font-size: 22px; }
	.writing {
		position: relative;
		display: flex;
		flex-direction: column;
		gap: 16px;
		min-width: 0;
		min-height: 0;
		padding: 8px 0 0 32px;
		border-left: 1px solid var(--rule);
	}
	.name { padding-right: 130px; font-size: clamp(40px, 4vw, 60px); line-height: 1.05; overflow-wrap: anywhere; }
	/* The description, written across ruled lines 40px apart. It scrolls on
	   the card if it's longer than the card has room for. */
	.message {
		display: flex;
		flex-direction: column;
		gap: 12px;
		flex: 1;
		min-height: 80px;
		overflow-y: auto;
		font-size: 24px;
		line-height: 40px;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		background: repeating-linear-gradient(transparent 0 39px, var(--rule) 39px 40px);
		background-attachment: local; /* the lines scroll with the writing */
	}
	.line { display: grid; grid-template-columns: 96px minmax(0, 1fr); align-items: baseline; column-gap: 12px; padding: 6px 0 4px; border-bottom: 1px solid var(--rule); }
	.line .label { font-size: 22px; color: var(--ink-soft); }
	.line a { font-size: 24px; color: var(--ink); overflow-wrap: anywhere; text-underline-offset: 4px; }
	.line .none { font-size: 22px; font-style: italic; color: var(--ink-soft); }
	/* The status as a postmark in the corner. */
	.status-mark {
		position: absolute;
		top: 0;
		right: 4px;
		display: grid;
		place-content: center;
		width: 112px;
		height: 112px;
		font-size: 16px;
		line-height: 1.2;
		letter-spacing: 0.08em;
		text-align: center;
		text-transform: uppercase;
		color: var(--mark);
		border: 3px solid var(--mark);
		border-radius: 50%;
		rotate: -14deg;
		opacity: 0.85;
	}
	.status-mark.good { --mark: #3d6b2c; }
	.status-mark.warn { --mark: #9a3b26; }

	/* ---- Special stamps stuck on the postcard ---- */
	.placed {
		position: absolute;
		z-index: 2;
		translate: -50% -50%;
		padding: 0;
		border: 0;
		background: none;
		touch-action: none;
	}
	button.placed { cursor: grab; }
	button.placed:active { cursor: grabbing; }
	.placed img { display: block; height: 96px; width: auto; max-width: 128px; filter: drop-shadow(0 3px 6px rgb(0 0 0 / 0.6)); }
	.placed .blank { display: grid; place-items: center; width: 80px; height: 96px; font-size: 16px; border: 2px dashed rgb(255 255 255 / 0.6); }

	@media (max-width: 640px) {
		.placed img { height: 64px; max-width: 86px; }
		.placed .blank { width: 54px; height: 64px; }
		.project-card { grid-template-columns: 1fr; grid-template-rows: auto; aspect-ratio: auto; padding: 20px 18px 24px; }
		.photo { max-height: 70vh; }
		.message { overflow: visible; }
		.writing { padding: 20px 0 0; border-left: 0; border-top: 1px solid var(--rule); }
		.name { padding-right: 100px; }
		.status-mark { top: 14px; width: 92px; height: 92px; font-size: 14px; }
	}
</style>
