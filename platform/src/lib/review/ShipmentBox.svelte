<script>
	// A reviewer bonus's box: the stamp box from the Figma's box opening
	// (nodes 293:1342 and 292:1330, as in BoxOpening.svelte), small. Shut
	// with its padlock until the shipment's earned; then open, with a ticket
	// standing in it. It shakes a little on hover. animate: play the opening
	// (the first time someone sees it open) instead of showing it open.
	import wood from '../assets/rail/wood.webp';
	import leak from '../assets/rail/leak.webp';
	import plateTopRight from '../assets/box/plate-top-right.png';
	import plateTopLeft from '../assets/box/plate-top-left.png';
	import plateBottomRight from '../assets/box/plate-bottom-right.png';
	import plateBottomLeft from '../assets/box/plate-bottom-left.png';
	import rivetTop from '../assets/box/rivet-top.png';
	import rivetBottom from '../assets/box/rivet-bottom.png';

	let { open = false, animate = false, tickets = 0, label = 'Bonus box' } = $props();
</script>

<div class="box" class:open class:animate style="--wood: url({wood}); --leak: url({leak})" role="img" aria-label={open ? `${label}, open: ${tickets} tickets` : `${label}, shut`}>
	<div class="shaker"><div class="chest">
		<span class="foot left"></span>
		<span class="foot right"></span>
		<span class="lid"></span>
		<span class="inside"><span class="inside-panel"></span></span>
		<span class="glow"></span>
		<div class="mouth">
			{#if open}
				<span class="ticket"><span class="admit">Admit</span><span class="count">+{tickets}</span></span>
			{/if}
		</div>
		<span class="base"></span>
		<span class="latch" aria-hidden="true">
			<span class="plate up right"><img src={plateTopRight} alt="" /></span>
			<span class="plate up left"><img src={plateTopLeft} alt="" /></span>
			<img class="rivet up" src={rivetTop} alt="" />
			<span class="lock hasp"></span>
			<span class="lock shackle"></span>
			<span class="lock body"></span>
			<span class="plate down right"><img src={plateBottomRight} alt="" /></span>
			<span class="plate down left"><img src={plateBottomLeft} alt="" /></span>
			<img class="rivet down" src={rivetBottom} alt="" />
		</span>
	</div></div>
</div>

<style>
	/* Drawn at the Figma's size (275px wide, 216px with the lid up) and
	   scaled down whole, so every measurement stays the Figma's. */
	.box {
		--s: 0.4;
		position: relative;
		flex: none;
		width: calc(275px * var(--s));
		height: calc(236px * var(--s));
	}
	.shaker { position: absolute; inset: 0; transform-origin: 50% 100%; }
	.chest {
		--under: #1f1f1f;
		position: absolute;
		left: 0;
		bottom: 0;
		width: 275px;
		height: 216px;
		transform-origin: 0 100%;
		scale: var(--s);
	}
	.chest > * { position: absolute; display: block; }
	/* A shadow on the floor. */
	.chest::before {
		content: '';
		position: absolute;
		left: -12px;
		right: -12px;
		bottom: -8px;
		height: 18px;
		border-radius: 50%;
		background: radial-gradient(closest-side, rgb(0 0 0 / 0.55), transparent);
	}

	/* A little shake on hover, about the middle of its foot. */
	.box:hover .shaker { animation: shake 480ms ease-in-out; }
	@keyframes shake {
		0%, 100% { rotate: 0deg; translate: 0 0; }
		20% { rotate: -2.5deg; translate: -1px 0; }
		40% { rotate: 2deg; translate: 1px 0; }
		60% { rotate: -1.5deg; translate: -1px 0; }
		80% { rotate: 1deg; translate: 0 0; }
	}

	.lid {
		left: 0;
		width: 275px;
		bottom: 107px;
		height: 38px;
		border-radius: 4px 4px 0 0;
		background: linear-gradient(rgb(69 52 27 / 0.8), rgb(69 52 27 / 0.8)), var(--under);
		box-shadow: 0 2px 4px rgb(0 0 0 / 0.25);
		overflow: hidden;
	}
	.lid::after {
		content: '';
		position: absolute;
		inset: 0;
		background: var(--wood) center / cover;
		opacity: 0.2;
	}
	.base,
	.foot {
		background: linear-gradient(rgb(69 52 27 / 0.8), rgb(69 52 27 / 0.8)), var(--wood) center / cover, var(--under);
		border-radius: 0 0 4px 4px;
		box-shadow: 0 4px 4px rgb(0 0 0 / 0.25);
	}
	.base { left: 0; bottom: 4px; width: 275px; height: 103px; }
	.foot { bottom: 0; width: 20px; height: 12px; }
	.foot.left { left: 8px; }
	.foot.right { left: 247px; }

	.inside {
		left: 0;
		width: 275px;
		bottom: 107px;
		height: 0;
		border-radius: 4px;
		background: linear-gradient(rgb(49 37 20 / 0.8), rgb(49 37 20 / 0.8)), var(--wood) center / cover, var(--under);
		box-shadow: 0 2px 4px rgb(0 0 0 / 0.25);
		overflow: hidden;
	}
	.inside-panel {
		position: absolute;
		left: 7px;
		width: 262px;
		top: 10.5%;
		height: 81.6%;
		border-radius: 4px;
		background: linear-gradient(rgb(37 27 13 / 0.8), rgb(37 27 13 / 0.8)), var(--wood) center / cover;
	}
	.glow {
		left: 50%;
		bottom: 90px;
		width: 260px;
		height: 170px;
		translate: -50% 0;
		border-radius: 50%;
		background: radial-gradient(closest-side, rgb(255 214 140 / 0.55), rgb(255 180 90 / 0.15) 60%, transparent);
		opacity: 0;
		pointer-events: none;
	}

	/* The ticket stands in the box, clipped below the rim. */
	.mouth {
		left: 0;
		right: 0;
		bottom: 107px;
		height: 120px;
		clip-path: inset(-60px -60px 0 -60px);
	}
	.ticket {
		position: absolute;
		left: 50%;
		bottom: 0;
		display: grid;
		place-items: center;
		align-content: center;
		width: 150px;
		height: 96px;
		translate: -50% 105%;
		rotate: -4deg;
		color: #3b2a14;
		/* Notches each side, like a punched ticket. */
		background: radial-gradient(circle at 0 50%, transparent 13px, #f1e4c4 14px) left / 51% 100% no-repeat,
			radial-gradient(circle at 100% 50%, transparent 13px, #f1e4c4 14px) right / 51% 100% no-repeat;
		filter: drop-shadow(0 4px 6px rgb(0 0 0 / 0.5));
		font-family: 'Crimson Pro', Georgia, serif;
		line-height: 1;
	}
	.ticket::before {
		content: '';
		position: absolute;
		inset: 9px 24px;
		border: 3px dashed rgb(59 42 20 / 0.35);
		border-radius: 6px;
	}
	.admit { font-size: 22px; letter-spacing: 0.18em; text-transform: uppercase; }
	.count { font-size: 50px; font-weight: 600; }

	.latch { inset: 0; pointer-events: none; }
	.latch > * { position: absolute; display: block; }
	.plate { width: 26.077px; }
	.plate img { display: block; width: 100%; }
	.plate.up { top: 85.141px; height: 22.859px; }
	.plate.up img { height: 22.148px; margin-top: 0.711px; }
	.plate.up.right { left: 138px; scale: 1 -1; }
	.plate.up.left { left: 111.923px; rotate: 180deg; }
	.plate.down { top: 110px; height: 26.835px; }
	.plate.down img { height: 26px; }
	.plate.down.right { left: 138px; }
	.plate.down.left { left: 111.923px; scale: -1 1; }
	.rivet.up { left: 137px; top: 85px; width: 2px; height: 4.259px; }
	.rivet.down { left: 137px; top: 132px; width: 2px; height: 5px; }
	.lock {
		border-radius: 2px;
		background: #4a4040;
		overflow: hidden;
	}
	.lock::after {
		content: '';
		position: absolute;
		inset: 0;
		background: var(--leak) center / cover;
		mix-blend-mode: multiply;
		opacity: 0.2;
	}
	.lock.hasp { left: 131px; top: 100px; width: 14px; height: 7px; box-shadow: 0 2px 4px rgb(0 0 0 / 0.25); }
	.lock.shackle { left: 135px; top: 104px; width: 6px; height: 9px; }
	.lock.body { left: 131px; top: 111px; width: 14px; height: 13px; box-shadow: 0 2px 4px rgb(0 0 0 / 0.25); }

	/* Open, as the Figma's open box: lid up, its underside showing, no latch. */
	.open .latch { opacity: 0; }
	.open .lid { bottom: 175px; height: 33px; }
	.open .inside { height: 76px; }
	.open .glow { opacity: 1; }
	.open .ticket { translate: -50% 18px; }

	/* Opening, the first time: the padlock drops, the lid swings up through
	   the partly open shape, then the ticket rises. */
	.open.animate .lock.body { animation: drop 320ms ease-in both; }
	.open.animate .latch { opacity: 1; animation: fade 260ms ease-out 220ms forwards; }
	.open.animate .lid { animation: lid 900ms cubic-bezier(0.3, 0, 0.2, 1) 300ms both; }
	.open.animate .inside { animation: inside 900ms cubic-bezier(0.3, 0, 0.2, 1) 300ms both; }
	.open.animate .glow { animation: glow 900ms ease-out 900ms both; }
	.open.animate .ticket { animation: rise 1000ms cubic-bezier(0.2, 0.9, 0.3, 1.15) 1000ms both; }
	@keyframes drop {
		to { translate: 0 10px; opacity: 0; }
	}
	@keyframes fade {
		to { opacity: 0; }
	}
	@keyframes lid {
		0% { bottom: 107px; height: 38px; }
		45% { bottom: 135px; height: 40px; }
		100% { bottom: 175px; height: 33px; }
	}
	@keyframes inside {
		0% { height: 0; }
		45% { height: 38px; }
		100% { height: 76px; }
	}
	@keyframes glow {
		from { opacity: 0; }
		to { opacity: 1; }
	}
	@keyframes rise {
		from { translate: -50% 105%; }
		to { translate: -50% 18px; }
	}

	@media (prefers-reduced-motion: reduce) {
		.box:hover .shaker { animation: none; }
		.open.animate * { animation-duration: 1ms !important; animation-delay: 0ms !important; }
	}
</style>
