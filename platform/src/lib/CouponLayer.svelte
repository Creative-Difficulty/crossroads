<script>
	// What the shop and the Emporium add for discount stamps (coupons.svelte.js):
	// the stamp box, the stamp following a drag, and a note while one's picked
	// or when sticking one fails. Only for people who have one to use.
	import StampBox from './StampBox.svelte';

	let { coupons } = $props();
	const drag = $derived(coupons.drag);
</script>

<svelte:window onkeydown={(e) => e.key === 'Escape' && coupons.picking && (coupons.picking = null)} />

{#if coupons.unused.length}
	<StampBox stamps={coupons.inBox} bind:open={coupons.open} ondragstart={coupons.startDrag} onpick={coupons.pick} onto="shop" />
{/if}
{#if drag?.moved && drag.stamp.type.image_url}
	<img class="drag-ghost" class:over={drag.over} src={drag.stamp.type.image_url} alt="" style="left: {drag.cx}px; top: {drag.cy}px" />
{/if}
<!-- Always in the page so screen readers hear it; takes no space while empty. -->
<div class="coupon-note" role="status" aria-live="polite">
	{#if coupons.picking}
		<p class="callout info">
			Pick something to stick {coupons.picking.type.name} on.
			<button type="button" class="link-btn" onclick={() => (coupons.picking = null)}>Cancel</button>
		</p>
	{:else if coupons.error}
		<p class="callout warn">
			{coupons.error}
			<button type="button" class="link-btn" onclick={() => (coupons.error = '')}>OK</button>
		</p>
	{/if}
</div>

<style>
	.drag-ghost {
		position: fixed;
		z-index: 40;
		height: 110px;
		width: auto;
		translate: -50% -50%;
		rotate: -6deg;
		pointer-events: none;
		opacity: 0.85;
		filter: drop-shadow(0 10px 18px rgb(0 0 0 / 0.6));
	}
	.drag-ghost.over { opacity: 1; rotate: 0deg; }
	/* Over the page's bottom edge, clear of the stamp box in the right corner. */
	.coupon-note {
		position: fixed;
		z-index: 30;
		left: 24px;
		bottom: 24px;
		max-width: min(560px, calc(100vw - 360px));
	}
	.coupon-note p { margin: 0; box-shadow: 0 6px 16px rgb(0 0 0 / 0.5); }
	@media (max-width: 820px) {
		.coupon-note { left: 12px; right: 12px; bottom: 76px; max-width: none; }
	}
</style>
