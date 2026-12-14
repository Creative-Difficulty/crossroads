<script>
	// The admin page's Orders tab: shop orders (Orders.svelte), and grants
	// (Grants.svelte), which go out through HCB and have their own queue.
	// ?view=grants picks grants, so a link or a reload stays on it.
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import Orders from './Orders.svelte';
	import Grants from './Grants.svelte';

	const views = { orders: 'Shop orders', grants: 'Grants' };
	const view = $derived(page.url.searchParams.get('view') === 'grants' ? 'grants' : 'orders');

	function show(key) {
		const url = new URL(page.url);
		if (key === 'grants') url.searchParams.set('view', 'grants');
		else url.searchParams.delete('view');
		url.searchParams.delete('hcb'); // a result from connecting, already shown
		goto(url, { replace: true, noScroll: true, keepFocus: true });
	}
</script>

<div class="views" role="tablist" aria-label="Fulfilment">
	{#each Object.entries(views) as [key, label]}
		<button role="tab" aria-selected={view === key} class:active={view === key} onclick={() => show(key)}>{label}</button>
	{/each}
</div>

{#key view}
	{#if view === 'grants'}<Grants />{:else}<Orders />{/if}
{/key}

<style>
	/* Smaller than the page's tabs, and boxed together, so it reads as a
	   switch inside Orders rather than more tabs. */
	.views {
		display: inline-flex;
		gap: 4px;
		padding: 4px;
		margin-bottom: 16px;
		background: var(--deep);
		border-radius: 12px;
	}
	.views button {
		padding: 6px 18px;
		font: inherit;
		font-size: 0.95em;
		color: var(--muted);
		background: transparent;
		border: 0;
		border-radius: 9px;
		cursor: pointer;
	}
	.views button:hover { color: var(--text); }
	.views button.active { color: var(--text); background: var(--head); }
</style>
