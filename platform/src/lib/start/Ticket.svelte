<script>
	// The train ticket people make on /start. It fills in as they answer, and
	// each setup step they finish is punched into it with the shape they
	// picked. The holes are real: they're cut out of the paper with a mask, so
	// whatever is behind the ticket shows through. A new one drops its little
	// piece of paper.
	import { untrack } from 'svelte';
	import { PUNCHES, SPOTS, punchMask } from './punches.js';

	let {
		passenger = '',
		number = null,
		destination = '', // 'trip' or 'shop'
		cargo = '',
		pace = '',
		punch = '', // a PUNCHES key
		marks = [] // the SPOTS that are punched
	} = $props();

	// Everything on the ticket is measured in hundredths of its width (cqw).
	const HOLE = 7.4, STUB_HOLE = 13;
	const spots = Object.keys(SPOTS).map((id, i) => ({ id, x: 9.5 + i * 15, y: 45.6, size: HOLE }));
	const stub = { id: 'stub', x: 89, y: 21, size: STUB_HOLE };

	const holes = $derived(punch ? [stub, ...spots.filter((s) => marks.includes(s.id))] : []);
	const mask = $derived.by(() => {
		const layers = holes.map((h) => `${punchMask(punch)} ${h.x - h.size / 2}cqw ${h.y - h.size / 2}cqw / ${h.size}cqw ${h.size}cqw no-repeat exclude`);
		// The two bites where the stub tears off.
		for (const y of [-2, 52]) layers.push(`radial-gradient(circle closest-side, #000 97%, transparent) 76cqw ${y}cqw / 4cqw 4cqw no-repeat exclude`);
		return [...layers, 'linear-gradient(#000 0 0)'].join(', ');
	});

	// Pieces of paper on their way down, and a jolt for each punch.
	let chads = $state([]);
	let paper;
	let next = 0;
	let before = null; // what was punched last time; null until the first look
	$effect(() => {
		const now = holes.map((h) => (h.id === 'stub' ? `stub ${punch}` : h.id));
		const fresh = before === null ? [] : holes.filter((_, i) => !before.includes(now[i]));
		before = now;
		if (!fresh.length || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
		untrack(() => {
			for (const h of fresh) chads.push({ ...h, key: next++, punch, turn: 140 + ((next * 97) % 260), drift: ((next * 53) % 14) - 7 });
			paper?.animate(
				[{ transform: 'none' }, { transform: 'translateY(5px) rotate(0.7deg) scale(0.988)', offset: 0.25 }, { transform: 'none' }],
				{ duration: 260, easing: 'cubic-bezier(0.2, 0.8, 0.2, 1)' }
			);
		});
	});

	const TO = { trip: 'Berlin & beyond', shop: 'The prize shop' };
	const spoken = $derived(
		[
			`Your ticket. Passenger: ${passenger || 'not known yet'}.`,
			destination && `To: ${TO[destination]}.`,
			cargo && `Carrying: ${cargo}.`,
			pace && `Pace: ${pace}.`,
			`Punched: ${marks.length ? marks.map((m) => SPOTS[m]).join(', ') : 'nothing yet'}.`
		]
			.filter(Boolean)
			.join(' ')
	);
</script>

{#snippet field(label, value, key)}
	<div class="field-{key}">
		<span class="label">{label}</span>
		{#key value}<span class="value" class:empty={!value}>{value || ' '}</span>{/key}
	</div>
{/snippet}

<div class="holder" role="img" aria-label={spoken}>
	<div class="shadow" aria-hidden="true">
		<div class="paper" bind:this={paper} style:mask>
			<div class="main-part">
				<div class="head"><b>Crossroads</b><span>Hack Club</span></div>
				<div class="fields">
					{@render field('Passenger', passenger, 'passenger')}
					{@render field('From', 'Home', 'from')}
					{@render field('To', TO[destination], 'to')}
					{@render field('Carrying', cargo, 'cargo')}
					{@render field('Pace', pace, 'pace')}
				</div>
			</div>
			<div class="stub">
				<span class="when">Feb 2027</span>
				<span class="number">{number ? `No. ${String(number).padStart(5, '0')}` : 'No. -----'}</span>
			</div>
			{#each spots as s}
				<span class="spot" class:off={punch && marks.includes(s.id)} style="left: {s.x}cqw; top: {s.y}cqw; --size: {s.size}cqw"></span>
				<span class="spot-name" style="left: {s.x}cqw">{SPOTS[s.id]}</span>
			{/each}
			{#if !punch}<span class="spot" style="left: {stub.x}cqw; top: {stub.y}cqw; --size: {stub.size}cqw"></span>{/if}
		</div>
	</div>
	{#each chads as c (c.key)}
		<svg
			class="chad"
			viewBox="0 0 24 24"
			aria-hidden="true"
			style="left: {c.x - c.size / 2}cqw; top: {c.y - c.size / 2}cqw; width: {c.size}cqw; --turn: {c.turn}deg; --drift: {c.drift}cqw"
			onanimationend={() => (chads = chads.filter((o) => o.key !== c.key))}
		>
			<path d={PUNCHES[c.punch].path} />
		</svg>
	{/each}
</div>

<style>
	.holder {
		--ink: #2b2522;
		--ink-soft: #5c524c;
		position: relative;
		container-type: inline-size;
		width: 100%;
		color: var(--ink);
		text-shadow: none;
		font-size-adjust: none;
	}
	/* On a parent of the mask, so light falls through the holes too. */
	.shadow { filter: drop-shadow(0 2px 2px rgb(0 0 0 / 0.35)) drop-shadow(0 18px 22px rgb(0 0 0 / 0.5)); }
	.paper {
		position: relative;
		display: flex;
		width: 100cqw;
		height: 54cqw;
		border-radius: 1.6cqw;
		background: linear-gradient(rgb(239 233 220 / 0.9), rgb(239 233 220 / 0.94)), var(--leak);
	}
	.main-part { width: 78cqw; padding: 3.4cqw 4cqw 0; }
	.head {
		display: flex;
		justify-content: space-between;
		align-items: baseline;
		padding-bottom: 1.4cqw;
		border-bottom: 0.4cqw double var(--ink);
		line-height: 1;
	}
	.head b { font-size: 6.2cqw; font-weight: 600; letter-spacing: -0.01em; }
	.head span { font-size: 3.5cqw; font-style: italic; color: var(--ink-soft); }
	.fields { display: grid; grid-template-columns: 26cqw minmax(0, 1fr); gap: 1.6cqw 3cqw; padding-top: 2cqw; }
	.field-passenger, .field-cargo, .field-pace { grid-column: 1 / -1; }
	.fields > div { display: flex; align-items: baseline; gap: 1.6cqw; min-width: 0; border-bottom: 1px dotted rgb(43 37 34 / 0.55); }
	.label { flex: none; font-size: 2.9cqw; font-style: italic; color: var(--ink-soft); }
	/* Typed in by the ticket machine. */
	.value {
		flex: 1;
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		font-family: 'Cutive Mono', 'Courier New', monospace;
		font-size: 3.7cqw;
		line-height: 1.35;
		-webkit-text-stroke: 0.02em currentColor;
		clip-path: inset(0 0 0 0);
		animation: type 0.5s steps(16);
	}
	@keyframes type { from { clip-path: inset(0 100% 0 0); } }

	.stub {
		position: relative;
		width: 22cqw;
		border-left: 0.5cqw dashed rgb(43 37 34 / 0.45);
		text-align: center;
	}
	.when { position: absolute; inset: 5cqw 0 auto; font-size: 4.2cqw; line-height: 1; }
	.number { position: absolute; inset: auto 0 5.4cqw; font-family: 'Cutive Mono', monospace; font-size: 2.9cqw; }
	/* Where a punch goes. */
	.spot {
		position: absolute;
		width: var(--size);
		height: var(--size);
		translate: -50% -50%;
		border: 1.5px dashed rgb(43 37 34 / 0.4);
		border-radius: 50%;
	}
	.spot.off { border-color: transparent; }
	.spot-name { position: absolute; top: 49.8cqw; translate: -50%; font-size: 2.7cqw; line-height: 1; color: var(--ink-soft); }

	.chad { position: absolute; z-index: 2; pointer-events: none; animation: drop 1s cubic-bezier(0.5, 0, 0.9, 0.6) forwards; }
	.chad path { fill: #efe9dc; }
	@keyframes drop {
		12% { transform: translate(0, -2cqw) rotate(12deg); opacity: 1; }
		80% { opacity: 1; }
		to { transform: translate(var(--drift), 60cqw) rotate(var(--turn)); opacity: 0; }
	}
	@media (prefers-reduced-motion: reduce) {
		.value { animation: none; }
	}
</style>
