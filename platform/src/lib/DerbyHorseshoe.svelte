<script>
	// A horseshoe in the bottom left corner of Home while one of the review
	// derby's panes is put away: the board to pick a reviewer from, put off
	// without a pick, or their pick's rank, dismissed. Clicking it brings
	// that pane back (see derby.svelte.js).
	//
	// The photo is "2heelcalks.jpg" by Montanabw on Wikimedia Commons (CC0),
	// cut out of its background.
	import { away, retrieve } from './derby.svelte.js';
	import horseshoe from './assets/derby/horseshoe.webp';

	// derby: GET /api/derby, or null until it's known.
	let { derby } = $props();

	const pickAway = $derived(!!derby?.running && derby.can_pick && !derby.pick && derby.reviewers.length > 0 && away.pick === derby.week_start);
	const statusAway = $derived(!!derby?.running && !!derby.pick && away.status === derby.week_start);
</script>

{#if pickAway || statusAway}
	<button class="horseshoe" onclick={retrieve} aria-label={pickAway ? 'Pick a reviewer for the derby' : 'Show your derby pick'} title={pickAway ? 'Pick a reviewer for the derby' : 'Your derby pick'}>
		<img src={horseshoe} alt="" draggable="false" />
	</button>
{/if}

<style>
	.horseshoe {
		position: fixed;
		left: 22px;
		bottom: 34px;
		z-index: 15;
		width: 76px;
		padding: 6px;
		background: none;
		border: 0;
		border-radius: 12px;
		opacity: 0.6;
		cursor: pointer;
		transition: opacity 0.2s, rotate 0.25s cubic-bezier(0.3, 1.6, 0.5, 1), scale 0.2s;
		animation: toss 0.5s cubic-bezier(0.3, 1.4, 0.5, 1) both;
	}
	.horseshoe img { display: block; width: 100%; filter: drop-shadow(0 3px 6px rgb(0 0 0 / 0.5)); }
	.horseshoe:hover, .horseshoe:focus-visible { opacity: 1; rotate: -10deg; scale: 1.06; }
	.horseshoe:focus-visible { outline: 2px solid #fff; outline-offset: 2px; }
	@keyframes toss { from { opacity: 0; translate: 0 30px; rotate: 40deg; } }
	@media (max-width: 820px) {
		.horseshoe { left: 10px; bottom: 26px; width: 58px; }
	}
	@media (prefers-reduced-motion: reduce) {
		.horseshoe { animation: none; transition: opacity 0.2s; }
		.horseshoe:hover, .horseshoe:focus-visible { rotate: none; scale: none; }
	}
</style>
