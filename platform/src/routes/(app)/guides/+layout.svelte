<script>
	// Every docs page sits beside the sidebar (see #lib/docs.js for what's in it).
	import { page } from '$app/state';
	import { nav } from '#lib/docs.js';

	let { children } = $props();
	const current = (href) => page.url.pathname === href;
	// The tab's title, set here for every docs page so that none keeps the last one's.
	const title = $derived(nav.flatMap((item) => item.pages ?? item).find((link) => current(link.href))?.title);
</script>

<svelte:head><title>{title ? `${title} · Crossroads` : 'Crossroads'}</title></svelte:head>

<div class="docs">
	<nav class="card docs-nav" aria-label="Docs">
		{#each nav as item}
			{#if item.pages}
				<section>
					<h2>{item.title}</h2>
					<ul>
						{#each item.pages as link}
							<li><a href={link.href} class:active={current(link.href)} aria-current={current(link.href) ? 'page' : undefined}>{link.title}</a></li>
						{/each}
					</ul>
				</section>
			{:else}
				<a href={item.href} class:active={current(item.href)} aria-current={current(item.href) ? 'page' : undefined}>{item.title}</a>
			{/if}
		{/each}
	</nav>
	<div class="docs-page">
		{@render children()}
	</div>
</div>

<style>
	.docs {
		display: grid;
		grid-template-columns: 260px minmax(0, 1fr);
		gap: 24px;
		align-items: start;
		max-width: 1240px;
		margin-inline: auto;
	}
	.docs-nav {
		position: sticky;
		top: 24px;
		gap: 14px;
		font-size: 28px;
	}
	.docs-nav h2 { font-size: 23px; color: var(--muted); text-transform: uppercase; letter-spacing: 0.08em; margin-bottom: 4px; }
	.docs-nav ul { list-style: none; padding: 0; display: flex; flex-direction: column; gap: 2px; }
	.docs-nav a { display: block; text-decoration: none; color: var(--muted); padding: 2px 10px; margin-inline: -10px; border-radius: 10px; }
	.docs-nav section a { padding-left: 22px; }
	.docs-nav a:hover { color: var(--text); background: rgb(255 255 255 / 0.08); }
	.docs-nav a.active { color: var(--text); background: rgb(255 255 255 / 0.14); }

	@media (max-width: 820px) {
		.docs { grid-template-columns: 1fr; }
		.docs-nav { position: static; }
	}
</style>
