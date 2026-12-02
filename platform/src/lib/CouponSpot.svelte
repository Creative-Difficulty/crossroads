<script>
	// Where a discount stamp goes on a shop item (coupons.svelte.js): the one
	// stuck on it, tilted over the corner of its picture, which peels off when
	// pressed; or, while a stamp from the box is picked, a button to stick it
	// here. It goes inside a positioned box round the item's picture.
	import { takesCoupons } from './coupons.svelte.js';

	let { coupons, item } = $props();
</script>

{#if item.coupon}
	{@const c = item.coupon}
	<button
		type="button"
		class="coupon"
		style="rotate: {c.rotation}deg"
		disabled={coupons.busy}
		onclick={() => coupons.peel(c.stamp_id)}
		title="Peel it off"
		aria-label="{c.type.name}: {c.percent}% off. Peel it off {item.name}"
	>
		{#if c.type.image_url}<img src={c.type.image_url} alt="" draggable="false" />{:else}<span class="blank">{c.type.name}</span>{/if}
		<span class="peel" aria-hidden="true">×</span>
	</button>
{:else if coupons.picking && takesCoupons(item)}
	<button type="button" class="here" disabled={coupons.busy} onclick={() => coupons.stick(coupons.picking, item.id)}>Stick it here</button>
{/if}

<style>
	.coupon {
		position: absolute;
		z-index: 2;
		right: -10px;
		bottom: -12px;
		padding: 0;
		border: 0;
		background: none;
		cursor: pointer;
	}
	/* --coupon-height lets a page with smaller pictures use a smaller stamp. */
	.coupon img { display: block; height: var(--coupon-height, 50px); width: auto; max-width: 68px; filter: drop-shadow(0 3px 6px rgb(0 0 0 / 0.6)); }
	.blank { display: grid; place-items: center; width: 44px; height: var(--coupon-height, 50px); font-size: 13px; color: var(--text); border: 2px dashed rgb(255 255 255 / 0.6); }
	/* Says it comes off, once they're on it. */
	.peel {
		position: absolute;
		top: -6px;
		right: -6px;
		display: grid;
		place-items: center;
		width: 22px;
		height: 22px;
		font-size: 18px;
		line-height: 1;
		color: var(--text);
		background: var(--deepest);
		border-radius: 50%;
		opacity: 0;
		transition: opacity 0.15s ease-out;
	}
	.coupon:hover .peel, .coupon:focus-visible .peel { opacity: 1; }
	@media (hover: none) { .peel { opacity: 1; } }
	.here {
		position: absolute;
		z-index: 2;
		inset: 0;
		padding: 6px;
		font: inherit;
		font-size: 18px;
		line-height: 1.1;
		color: var(--text);
		background: rgb(0 0 0 / 0.6);
		border: 3px dashed var(--info);
		border-radius: inherit;
		cursor: pointer;
	}
	.here:hover, .here:focus-visible { background: rgb(29 42 61 / 0.85); }
</style>
