<script>
	// The event date poll above the train on Home, from the Figma's Home frame
	// (live site · Dec 1): a station silhouette whose two departure boards are
	// the two dates, trees either side, grey mountains behind, and a note on
	// the platform. Pick a board to vote; pick the other to change it
	// (GET /api/event-poll, PUT /api/event-poll/vote). Once they've voted,
	// Home has a line under the train for taking it back, which opens the
	// poll again (see eventpoll.svelte.js).
	//
	// It opens like the community goal did: a moment after Home appears the
	// section opens from nothing, pushing the train down, while the scene
	// rises up out of it. It stays mounted on Shop and Boxes, folded away, so
	// arriving at or leaving Home can animate. It folds shut while the train
	// slides off rather than holding the train back, so clicking through the
	// top bar quickly never queues anything up.
	//
	// The layers sit at different depths and shift a little against each
	// other as the pointer moves, and the mountains sink slower than the page
	// as it scrolls.
	import { onMount, untrack } from 'svelte';
	import { api, get, peek } from './api.js';
	import { rail } from './rail.svelte.js';
	import { eventPoll, onRetract } from './eventpoll.svelte.js';
	import mountainsBack from './assets/poll/mountains-back.svg';
	import mountainsFront from './assets/poll/mountains-front.svg';
	import groundFade from './assets/poll/ground-fade.png';
	import canopy from './assets/poll/canopy.svg';
	import rock from './assets/poll/rock.svg';
	import train from './assets/poll/train.svg';
	import tree9 from './assets/poll/tree-group9.svg';
	import tree10 from './assets/poll/tree-group10.svg';
	import tree12 from './assets/poll/tree-group12.svg';
	import tree13 from './assets/poll/tree-group13.svg';
	import tree14 from './assets/poll/tree-group14.svg';
	import tree15 from './assets/poll/tree-group15.svg';
	import tree16 from './assets/poll/tree-group16.svg';

	let { open = false } = $props();

	// The dates, from the server once it answers; these until then.
	const FALLBACK = [
		{ id: 'feb-9', label: 'Feb 9th' },
		{ id: 'feb-16', label: 'Feb 16th' }
	];
	const cached = peek('/event-poll');
	let poll = $state(cached ?? null);
	// It only opens for someone who hasn't voted yet, once that's known.
	let loaded = $state(!!cached);
	let votedBefore = $state(!!cached?.mine);
	let error = $state('');
	let saying = $state(''); // for screen readers, once a vote is saved
	const options = $derived((poll?.options ?? FALLBACK).slice(0, 2));
	onMount(() => {
		get('/event-poll')
			.then((p) => {
				poll = p;
				if (!voted) votedBefore = !!p.mine;
				loaded = true;
			})
			.catch(() => {});
	});

	// Voting: the board they click lights up (and the other stops answering
	// the pointer), and the black train from the Figma rides in at once,
	// stops at the station and rides away while the vote is saved. Once it's gone the
	// poll folds away, the train below comes back up, and Home is as it is
	// without the poll; it doesn't open for them again.
	let picked = $state(null); // the board they clicked
	let voted = $state(false); // their vote is saved
	let riding = $state(false); // the train is on its way through
	let rideOver = false; // it's gone off the right, maybe before the vote saved
	let lightsOut = $state(false); // the train has covered the light, which goes out behind it
	let lightsTimer;
	const LIGHTS_OUT = 1150; // ms after the click: the train is stopping, right over the light
	let done = $state(false); // it's gone: the poll stays folded from now on
	async function vote(option) {
		if (picked) return;
		picked = option.id;
		error = '';
		// The train sets off on the click; the vote saves while it comes in.
		if (!still()) {
			riding = true;
			lightsTimer = setTimeout(() => (lightsOut = true), LIGHTS_OUT);
		}
		try {
			if (poll?.mine !== option.id) poll = await api('PUT', '/event-poll/vote', { choice: option.id });
			voted = true;
			saying = `Voted for ${option.label}. Thanks!`;
			if (still()) setTimeout(() => (done = true), 700);
			else if (rideOver) done = true;
		} catch (e) {
			// Not saved: the train goes back to waiting, and they can try again.
			picked = null;
			riding = rideOver = lightsOut = false;
			clearTimeout(lightsTimer);
			error = e.message;
		}
	}
	function rode(e) {
		if (!e.animationName.endsWith('ride')) return;
		if (voted) done = true;
		else rideOver = true; // folds as soon as the vote is saved
	}

	// Home's line under the train shows their vote once the poll has folded
	// away. Taking it back there opens the poll again, as it was before they
	// voted the first time.
	$effect(() => {
		eventPoll.voted = loaded && (votedBefore || done) ? (options.find((o) => o.id === poll?.mine) ?? null) : null;
		eventPoll.closed = !!poll?.closed;
	});
	onRetract((p) => {
		poll = p;
		votedBefore = voted = done = rideOver = false;
		picked = null;
		error = saying = '';
	});


	// shown: open, or opening. settled: fully open, so the ground's fade and
	// the trees' feet can hang down behind the train instead of being clipped.
	let shown = $state(false);
	let settled = $state(false);
	const still = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
	// Once voting has closed it stays folded for everyone.
	const wanted = $derived(open && loaded && !votedBefore && !done && !poll?.closed);
	$effect(() => {
		if (!wanted) {
			shown = settled = riding = lightsOut = false;
			clearTimeout(lightsTimer);
			// Leaving Home after voting, even with the train still going, counts
			// as done; otherwise the boards are dark again next time.
			if (untrack(() => voted)) done = true;
			else picked = null;
			return;
		}
		// Two frames first, so a fresh load paints it folded; then a beat
		// longer if the train is still sliding or rolling in.
		let timer;
		let frame = requestAnimationFrame(
			() =>
				(frame = requestAnimationFrame(() => {
					timer = setTimeout(
						() => {
							shown = true;
							if (still()) settled = true;
						},
						untrack(() => rail.traveled) ? 420 : 180
					);
				}))
		);
		return () => {
			cancelAnimationFrame(frame);
			clearTimeout(timer);
		};
	});
	function opened(e) {
		if (e.target === section && e.propertyName === 'grid-template-rows' && shown) settled = true;
	}

	// Each board's light (the Figma's Ellipse 19, under the board): off,
	// part lit while pointed at or focused, lit for their vote. Pointing at
	// it just fades it up; voting makes it flare past full and settle back,
	// like a bulb catching. Once one's picked the other stays dark, and the
	// picked one goes out while the train stops over it. Both stay dark until
	// the scene has risen.
	let hover = $state(null);
	const lamps = [];
	const LEVELS = { off: [0], warm: [0.42], on: [0.86, 1] }; // [goal, peak]
	const DURATION = { off: 320, warm: 380, on: 640 }; // ms
	const levels = $derived(options.map((o) => (!settled || lightsOut ? 'off' : picked === o.id ? 'on' : !picked && hover === o.id ? 'warm' : 'off')));
	const last = [];
	$effect(() => {
		levels.forEach((level, i) => {
			const el = lamps[i];
			if (!el || last[i] === level) return;
			last[i] = level;
			const from = Number(getComputedStyle(el).opacity);
			for (const a of el.getAnimations()) a.cancel();
			const [goal, peak] = LEVELS[level];
			const frames =
				peak === undefined || still()
					? [{ opacity: from }, { opacity: goal }]
					: [{ opacity: from }, { opacity: peak, offset: 0.36 }, { opacity: goal }];
			el.animate(frames, { duration: DURATION[level], easing: 'cubic-bezier(0.3, 0.7, 0.4, 1)', fill: 'forwards' });
		});
	});

	// Parallax: --px is the pointer across the window (-1 left … 1 right),
	// --sy how far the page has scrolled. Written straight onto the section,
	// at most once a frame, so nothing re-renders.
	let section;
	$effect(() => {
		if (!shown || still()) return;
		let frame = 0;
		let px = 0;
		const write = () => {
			frame = 0;
			section.style.setProperty('--px', px.toFixed(3));
			section.style.setProperty('--sy', `${Math.min(scrollY, 700)}px`);
		};
		const queue = () => (frame ||= requestAnimationFrame(write));
		const move = (e) => {
			if (e.pointerType !== 'mouse') return;
			px = (e.clientX / innerWidth) * 2 - 1;
			queue();
		};
		addEventListener('pointermove', move, { passive: true });
		addEventListener('scroll', queue, { passive: true });
		write();
		return () => {
			cancelAnimationFrame(frame);
			removeEventListener('pointermove', move);
			removeEventListener('scroll', queue);
			section.style.setProperty('--px', '0');
			section.style.setProperty('--sy', '0px');
		};
	});
</script>

<section class="poll" class:shown class:settled class:riding class:picked={!!picked} bind:this={section} aria-labelledby="poll-title" inert={!wanted} ontransitionend={opened}>
	<div class="fold">
		<div class="stage">
			<!-- Back to front, in the Home frame's coordinates (1728 wide). -->
			<div class="layer ridge-back" aria-hidden="true">
				<img class="part" src={mountainsBack} alt="" style="--x: -243; --y: 81; --w: 2401; --h: 462" />
			</div>
			<div class="layer ridge-front" aria-hidden="true">
				<img class="part" src={mountainsFront} alt="" style="--x: -243; --y: 81; --w: 2401; --h: 462" />
			</div>

			<div class="layer mid" aria-hidden="true">
				<img class="part" src={tree9} alt="" style="--x: 1443.93; --y: 182.8; --w: 161.364; --h: 272.407" />
				<img class="part mirror" src={tree13} alt="" style="--x: 146.7; --y: 166.8; --w: 161.364; --h: 272.407" />
				<span class="part tilt" style="--x: 1334.68; --y: 225.28; --w: 150.284; --h: 208.873">
					<img src={tree12} alt="" style="rotate: 4.42deg" />
				</span>
				<span class="part tilt" style="--x: 267.04; --y: 209.28; --w: 150.284; --h: 208.873">
					<img src={tree15} alt="" style="rotate: 175.58deg; scale: 1 -1" />
				</span>
			</div>

			<div class="layer ground">
				<span class="part fill round" aria-hidden="true" style="--x: 614; --y: 385; --w: 461; --h: 56"></span>
				<img class="part fade" src={groundFade} alt="" aria-hidden="true" style="--x: -163; --y: 413; --w: 2020; --h: 114" />
				<span class="part fill" aria-hidden="true" style="--x: 661; --y: 203; --w: 16; --h: 231"></span>
				<span class="part fill" aria-hidden="true" style="--x: 1014; --y: 203; --w: 16; --h: 231"></span>
				<img class="part" src={canopy} alt="" aria-hidden="true" style="--x: 645; --y: 167; --w: 398.608; --h: 70" />
				<img class="part" src={rock} alt="" aria-hidden="true" style="--x: 1206.5; --y: 397.5; --w: 78; --h: 31" />

				{#each options as option, i (option.id)}
					{@const x = 690 + 172 * i}
					<!-- The rods it hangs from, and the bench under it. -->
					<span class="part fill round" aria-hidden="true" style="--x: {x + 22}; --y: 198; --w: 9; --h: 76"></span>
					<span class="part fill round" aria-hidden="true" style="--x: {x + 110}; --y: 198; --w: 9; --h: 76"></span>
					<span class="part fill" aria-hidden="true" style="--x: {x + 11}; --y: 354; --w: 120; --h: 8"></span>
					<span class="part fill" aria-hidden="true" style="--x: {x + 23}; --y: 364; --w: 96; --h: 4"></span>
					<span class="part fill" aria-hidden="true" style="--x: {x + 21}; --y: 358; --w: 8; --h: 49"></span>
					<span class="part fill" aria-hidden="true" style="--x: {x + 114}; --y: 358; --w: 8; --h: 49"></span>

					<!-- Its light, between the board and the bench. -->
					<span class="part light" aria-hidden="true" bind:this={lamps[i]} style="--x: {x + 35}; --y: 286; --w: 68; --h: 68"></span>

					<button
						class="part board"
						class:lit={levels[i] === 'on'}
						style={`--x: ${x}; --y: 252; --w: 142; --h: 38`}
						aria-pressed={picked === option.id}
						onpointerenter={() => (hover = option.id)}
						onpointerleave={() => hover === option.id && (hover = null)}
						onfocus={() => (hover = option.id)}
						onblur={() => hover === option.id && (hover = null)}
						onclick={() => vote(option)}
					>
						<span class="when">Departing  at:</span>
						<span class="date">{option.label}</span>
					</button>
				{/each}

				<!-- The title across the canopy, between two rules, as the
				     "Coming soon (mountains)" component draws it. -->
				<h2 id="poll-title" class="part title" style="--x: 633.5; --y: 178.5; --w: 418; --h: 36">Event Date Poll</h2>
			</div>

			<div class="layer near" aria-hidden="true">
				<img class="part" src={tree10} alt="" style="--x: 1568; --y: 177; --w: 210.297; --h: 318.165" />
				<img class="part mirror" src={tree14} alt="" style="--x: -4; --y: 129.37; --w: 189.848; --h: 317.035" />
				<img class="part mirror" src={tree14} alt="" style="--x: 1520; --y: 138; --w: 189.848; --h: 317.035" />
				<img class="part" src={tree16} alt="" style="--x: 42.15; --y: 122; --w: 189.848; --h: 317.035" />
			</div>


			<!-- The black train, waiting off to the left until they vote. It rides
			     in front of everything but the note: the station, the trees and
			     the lights. -->
			<div class="layer line" aria-hidden="true">
				<img class="part train" src={train} alt="" style="--x: -1477; --y: 262; --w: 1547; --h: 153" onanimationend={rode} />
			</div>

			<!-- The note on the platform, in front of the train. -->
			<p class="blurb">
				We approach a junction in the track, what route should we take? Many people felt that the original date of the 16th of February wasn't a good fit, so we
				decided to leave it up to the community! vote on what date you think the event should run.
			</p>

			{#if error}<p class="error" role="alert">{error}</p>{/if}
			<p class="visually-hidden" aria-live="polite">{saying}</p>
		</div>
	</div>
</section>

<style>
	/* Laid out in the Home frame's design pixels: --bu is one of them at the
	   page's width (1728 across), as the top bar does. On narrow screens a
	   design pixel stops shrinking at 0.62px (or where the platform would
	   no longer fit), so the boards stay readable; the trees run off the
	   sides and the station stays centred. */
	.poll {
		container-type: inline-size;
		overflow-x: clip;
		--px: 0;
		--sy: 0px;
	}
	.stage {
		--bu: max(100cqw / 1728, min(0.62px, (100cqw - 32px) / 470));
		--top: 145; /* the frame's y at the top of the stage: the top bar's foot */
		--foot: 459; /* …and at its foot: 24px above where the train's rail starts (483) */
		position: relative;
		height: calc((var(--foot) - var(--top)) * var(--bu));
		font-size-adjust: none; /* Crimson Pro at the Figma's sizes */
		color: var(--text);
	}

	/* Folding, as the community goal did: the section's height opens from
	   nothing (pushing the train down) and the layers rise in from below,
	   the far ones first. Each state's transitions are the ones used going
	   into it, so closing runs the other way, and quicker, so it's done
	   about when the train has slid away. */
	.poll { display: grid; grid-template-rows: 0fr; transition: grid-template-rows 0.45s cubic-bezier(0.65, 0, 0.35, 1) 0.08s; }
	.poll.shown { grid-template-rows: 1fr; transition: grid-template-rows 0.7s cubic-bezier(0.65, 0, 0.35, 1); }
	.fold { min-height: 0; overflow: hidden; }
	/* Once it's fully open, the ground's fade and the trees' feet hang on down
	   behind the train (which paints over them), as drawn. */
	.settled .fold { overflow: visible; }

	/* Each layer is the whole frame, placed so the frame's x 849 (where the
	   Figma centres the train car under the station) is the page's centre,
	   where the app centres the car. The pointer shifts each one sideways in
	   proportion to its depth (--k): the far ones with it, the near ones
	   against it, the station holding still. */
	.layer {
		--k: 0;
		position: absolute;
		inset: 0;
		left: calc(50cqw - 849 * var(--bu));
		pointer-events: none;
		translate: calc(var(--px) * var(--k) * var(--bu)) 0;
		transform: translateY(calc(170 * var(--bu)));
		opacity: 0;
		transition:
			translate 0.9s cubic-bezier(0.2, 0.8, 0.2, 1),
			transform 0.4s cubic-bezier(0.55, 0, 1, 0.45),
			opacity 0.3s ease-in;
	}
	.shown .layer {
		transform: translateY(0);
		opacity: 1;
		transition:
			translate 0.9s cubic-bezier(0.2, 0.8, 0.2, 1),
			transform 0.95s cubic-bezier(0.16, 1, 0.3, 1) var(--delay, 0s),
			opacity 0.35s ease-out var(--delay, 0s);
	}
	.ridge-back { --k: 18; --delay: 0s; --sink: 0.2; }
	.ridge-front { --k: 11; --delay: 0.06s; --sink: 0.12; }
	.line { --k: -12; --delay: 0.09s; } /* nearest of all but the note */
	.mid { --k: 5; --delay: 0.12s; }
	.ground { --delay: 0.18s; }
	.near { --k: -10; --delay: 0.24s; }
	/* The mountains also sink slower than the page scrolls, the back ridge
	   more, and stay behind the ground: their layers clip at the stage's
	   top and foot. */
	.ridge-back, .ridge-front { overflow: visible clip; }
	.ridge-back .part, .ridge-front .part { translate: 0 calc(var(--sy) * var(--sink)); transition: translate 0.5s cubic-bezier(0.2, 0.8, 0.2, 1); }
	.ground .board { pointer-events: auto; }

	/* The black train waits just off the left edge (80 design px clear of it;
	   the Figma has it peeking in), and once they've voted rides in, slowing
	   to stop with the locomotive at the end of the platform, stops for a
	   moment, then pulls away, picking up speed, and off the right edge. Its end fires
	   animationend, which folds the poll away. */
	.train { transform: translateX(calc(-150 * var(--bu))); }
	/* Like a real train: it comes in fast (3200 design px a second) and
	   brakes over its last 1100, easing off the brakes as it slows so it
	   settles into the stop rather than halting. It waits a moment, then
	   pulls away the same way in reverse, only quicker: creeping at first,
	   picking up speed over 600 until it's back at 3200 a second as it
	   leaves. Both are cubic eases, which meet the cruising speed exactly,
	   so there's no jolt. The keyframes are laid out for 2.32s (0.04s in,
	   1.03s braking, 0.18s stopped, 0.56s pulling away, 0.5s out) and run
	   over 2.5s, a touch slower: top speed about 2970 a second. */
	.riding .train { animation: ride 2.5s both; }
	@keyframes ride {
		0% { transform: translateX(calc(-150 * var(--bu))); animation-timing-function: linear; }
		1.9% { transform: translateX(calc(-10 * var(--bu))); animation-timing-function: cubic-bezier(0.333, 1, 0.667, 1); }
		46.3% { transform: translateX(calc(1090 * var(--bu))); animation-timing-function: linear; }
		54% { transform: translateX(calc(1090 * var(--bu))); animation-timing-function: cubic-bezier(0.333, 0, 0.667, 0); }
		78.3% { transform: translateX(calc(1690 * var(--bu))); animation-timing-function: linear; }
		100% { transform: translateX(calc(3305 * var(--bu))); }
	}
	/* Once a date's picked, all the white words fade (the title and its
	   rules, the boards' text and the note), leaving the light as the only
	   white while the train comes through. */
	.title, .board span { transition: opacity 0.35s ease-out; }
	.picked .title, .picked .board span, .shown.picked .blurb { opacity: 0; transition: opacity 0.35s ease-out; }
	/* Once a date's picked the boards stop answering the pointer. */
	.picked .board { cursor: default; }

	/* A part of the frame at its Figma box. */
	.part {
		position: absolute;
		display: block;
		max-width: none;
		left: calc(var(--x) * var(--bu));
		top: calc((var(--y) - var(--top)) * var(--bu));
		width: calc(var(--w) * var(--bu));
		height: calc(var(--h) * var(--bu));
		margin: 0;
	}
	.fill { background: #000; }
	.round { border-radius: calc(4 * var(--bu)); }
	.fade { object-fit: cover; }
	.mirror { scale: -1 1; }
	.tilt { display: flex; align-items: center; justify-content: center; }
	.tilt img { flex: none; width: calc(135.349 * var(--bu)); height: calc(199.035 * var(--bu)); max-width: none; }

	/* "Event Date Poll" between two rules, 14 apart, with the component's
	   drop shadow. The component's rules are 98 long, which runs past the
	   canopy's ends; at 60 the whole title sits inside the black roof. */
	.title {
		display: flex;
		align-items: center;
		justify-content: center;
		gap: calc(14 * var(--bu));
		font-size: max(18px, calc(32 * var(--bu)));
		font-weight: 400;
		line-height: normal;
		color: #fff;
		white-space: nowrap;
		text-shadow: 0 1px 3px rgb(0 0 0 / 0.75);
	}
	.title::before, .title::after {
		content: '';
		flex: none;
		width: calc(60 * var(--bu));
		height: 2px;
		background: #fff;
	}

	/* A departure board: the date to vote for. Its two lines sit where the
	   Figma has them: "Departing at:" 2 below the top, the date 16 below. */
	.board {
		padding: 0;
		border: 0;
		border-radius: calc(4 * var(--bu));
		background: #000;
		color: #fff;
		font: inherit;
		line-height: normal;
		cursor: pointer;
	}
	/* What can be pointed at and clicked runs from the board down to the
	   foot of the bench under it (frame y 252 to 407), light and all. */
	.board::after { content: ''; position: absolute; left: 0; right: 0; top: 0; height: calc((407 - 252) * var(--bu)); }
	.board span { position: absolute; left: 0; right: 0; text-align: center; white-space: pre; }
	.when { top: calc(2 * var(--bu)); font-size: max(9px, calc(11 * var(--bu))); color: #dbdbdb; }
	.date { top: calc(16 * var(--bu)); font-size: max(12px, calc(16 * var(--bu))); }
	.board:focus-visible { outline: 2px solid #fff; outline-offset: 3px; box-shadow: 0 0 0 3px #000; }

	/* The light: Ellipse 19's white radial glow, clear by 75% of the way
	   out. Dark until animated (see the script). */
	.light {
		opacity: 0;
		pointer-events: none;
		border-radius: 50%;
		background: radial-gradient(closest-side, #fff, rgb(255 255 255 / 0) 75%);
	}

	/* The note on the platform: Cutive Mono 12, centred, 447 wide. */
	.blurb {
		position: absolute;
		left: calc(50cqw - 849 * var(--bu) + 621 * var(--bu));
		top: calc((393 - var(--top)) * var(--bu));
		width: calc(447 * var(--bu));
		margin: 0;
		font-family: 'Cutive Mono', ui-monospace, monospace;
		font-size: max(10px, calc(12 * var(--bu)));
		line-height: normal;
		text-align: center;
		color: #fff;
		/* It overlaps the benches' feet, which belong to the boards' click zones. */
		pointer-events: none;
		opacity: 0;
		transition: opacity 0.2s ease-in;
	}
	.shown .blurb { opacity: 1; transition: opacity 0.45s ease-out 0.7s; }

	.error {
		position: absolute;
		left: 50%;
		bottom: calc(4 * var(--bu));
		translate: -50% 0;
		margin: 0;
		font-size: max(14px, calc(18 * var(--bu)));
		color: var(--warn);
		white-space: nowrap;
	}
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }

	/* Narrow: the note can't fit on the platform at a readable size, so it
	   runs under the scene on a black plate of its own, longer than the
	   ground's fade. */
	@container (max-width: 820px) {
		.stage { height: auto; min-height: calc((var(--foot) - var(--top)) * var(--bu)); padding: calc((393 - var(--top)) * var(--bu)) 16px 12px; box-sizing: border-box; }
		.blurb { position: relative; left: auto; top: auto; width: auto; max-width: 420px; margin-inline: auto; padding: 6px 10px; border-radius: 4px; background: #000; font-size: 12px; }
	}

	@media (prefers-reduced-motion: reduce) {
		.poll, .poll.shown, .layer, .shown .layer, .ridge-back .part, .ridge-front .part, .blurb, .shown .blurb { transition: none; }
	}
</style>
