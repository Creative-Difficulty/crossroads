<script>
	// Under the train on Home once they've picked a reviewer for the week's
	// review derby (see DerbyPick.svelte), from the Figma's Review Derby page:
	// a small board of the same turf with their pick's picture, where their
	// pick ranks, and their reviews so far over the reviews of the reviewer
	// just ahead (on their own when nobody's ahead). "dismiss me" beside it
	// puts it away for the rest of the week, or until they click the
	// horseshoe in the corner (DerbyHorseshoe.svelte).
	import { reviewCount } from './format.js';
	import { away, dismissStatus } from './derby.svelte.js';
	import board from './assets/derby/board.webp';
	import frame from './assets/derby/frame.webp';
	import grass from './assets/derby/grass.webp';

	// derby: GET /api/derby, or null until it's known.
	let { derby } = $props();

	const pick = $derived(derby?.running && derby.pick && away.status !== derby.week_start ? derby.pick : null);
	let failed = $state(false); // their picture didn't load
	// "1st", "2nd", "3rd", "11th": the number and its ending, set separately.
	const ending = (n) => (n % 100 > 10 && n % 100 < 14 ? 'th' : (['th', 'st', 'nd', 'rd'][n % 10] ?? 'th'));
</script>

{#if pick}
	<section class="status" aria-label="Your pick for this week's review derby">
		<div class="board" style:background-image="url({frame})">
			<div class="turf" style:background-image="url({grass})"></div>
			<span class="picture">
				{#if pick.reviewer.slack_id && !failed}
					<img src="https://cachet.dunkirk.sh/users/{pick.reviewer.slack_id}/r" alt={pick.reviewer.name} title={pick.reviewer.name} draggable="false" onerror={() => (failed = true)} />
				{:else}
					<span class="initial" title={pick.reviewer.name}>{pick.reviewer.name.slice(0, 1).toUpperCase()}</span>
				{/if}
			</span>
			<h2 class="sign" style:background-image="url({board})">YOUR PICK</h2>
			<dl>
				<div class="rank">
					<dt>RANK:</dt>
					<dd class="plaque" style:background-image="url({board})">
						<!-- A pick who's opted out since isn't ranked. -->
						{#if pick.rank}<span class="gold"><span class="place">{pick.rank}</span>{ending(pick.rank)}</span>{:else}<span class="gold">–</span>{/if}
					</dd>
				</div>
				<div class="reviews">
					<dt>{pick.next_points == null ? 'REVIEWS:' : 'REVIEWS/NEXT:'}</dt>
					<dd class="plaque" style:background-image="url({board})">
						<span class="violet">{reviewCount(pick.points)}{#if pick.next_points != null}/{reviewCount(pick.next_points)}{/if}</span>
					</dd>
				</div>
			</dl>
		</div>
		<button class="dismiss" onclick={() => dismissStatus(derby.week_start)}>dismiss me</button>
	</section>
{/if}

<style>
	/* One Figma pixel of the 899-wide board, or less where it doesn't fit
	   with "dismiss me" beside it. */
	.status {
		--du: min(1px, (100cqw - 44px) / 899);
		container-type: inline-size;
		position: relative;
		z-index: 1;
		display: flex;
		justify-content: center;
		align-items: center;
		gap: calc(16 * var(--du));
		font-family: 'Crimson Pro', Georgia, serif;
		/* Home's text has a shadow for the photo behind it; nothing here does. */
		text-shadow: none;
		animation: arrive 0.5s cubic-bezier(0.2, 0.8, 0.3, 1) both;
	}
	@keyframes arrive { from { opacity: 0; translate: 0 18px; } }
	.board {
		position: relative;
		flex: none;
		width: calc(899 * var(--du));
		height: calc(375 * var(--du));
		background: #2b2118 center / cover;
		border-radius: calc(24 * var(--du));
		box-shadow: inset 0 0 0 1px rgb(0 0 0 / 0.35);
	}
	.turf {
		position: absolute;
		inset: calc(21 * var(--du)) calc(24 * var(--du));
		background: #5cc03c center / cover;
		border: calc(15 * var(--du)) solid #382b1e;
		border-radius: calc(24 * var(--du));
	}
	.picture {
		position: absolute;
		left: calc(61 * var(--du));
		top: calc(81 * var(--du));
		width: calc(214 * var(--du));
		height: calc(214 * var(--du));
		box-sizing: border-box;
		overflow: hidden;
		border: calc(6 * var(--du)) solid #382b1e;
		border-radius: 50%;
	}
	.picture img, .initial { display: block; width: 100%; height: 100%; object-fit: cover; }
	.initial { display: grid; place-items: center; color: #fff; font-size: calc(110 * var(--du)); background: #382b1e; }
	.sign, .plaque { box-sizing: border-box; background: #6b3a22 center / cover; border: calc(3 * var(--du)) solid #000; }
	.sign {
		position: absolute;
		left: calc(361 * var(--du));
		top: calc(46 * var(--du));
		display: grid;
		place-items: center;
		width: calc(395 * var(--du));
		height: calc(110 * var(--du));
		margin: 0;
		color: #fff;
		font-size: calc(60 * var(--du));
		font-weight: 400;
		line-height: 1;
	}
	dl { margin: 0; }
	.rank, .reviews { position: absolute; top: calc(166 * var(--du)); display: grid; justify-items: center; }
	.rank { left: calc(304 * var(--du)); width: calc(155 * var(--du)); }
	.reviews { left: calc(479 * var(--du)); width: calc(347 * var(--du)); }
	dt { height: calc(53 * var(--du)); color: #000; line-height: calc(51 * var(--du)); white-space: nowrap; }
	.rank dt { font-size: calc(55 * var(--du)); }
	.reviews dt { font-size: calc(50 * var(--du)); }
	.plaque {
		display: grid;
		place-items: center;
		width: 100%;
		height: calc(102 * var(--du));
		margin: 0;
		font-size: calc(48 * var(--du));
		line-height: 1;
		border-radius: calc(24 * var(--du));
	}
	.gold, .violet { color: transparent; background-clip: text; -webkit-background-clip: text; }
	.gold { background-image: linear-gradient(to top, #f2b022, #fff 62%); }
	.violet { font-size: calc(75 * var(--du)); background-image: linear-gradient(to top, #cf22f2, #fff 62%); }
	.place { font-size: calc(75 * var(--du)); }
	/* Reads up the board's right-hand side. */
	.dismiss {
		flex: none;
		padding: calc(8 * var(--du)) 2px;
		color: #fff;
		font: inherit;
		font-size: max(14px, calc(30 * var(--du)));
		line-height: 1;
		writing-mode: vertical-rl;
		background: none;
		border: 0;
		border-radius: 6px;
		cursor: pointer;
	}
	.dismiss:hover { text-decoration: underline; text-underline-offset: 0.15em; }
	.dismiss:focus-visible { outline: 2px solid #fff; outline-offset: 2px; }
	@media (prefers-reduced-motion: reduce) {
		.status { animation: none; }
	}
</style>
