<script>
	// The review derby's pick, from the Figma's Review Derby page: a wooden
	// board of racetrack turf with a lane for each reviewer who's opted in.
	// It comes down over Home for someone who can pick this week and hasn't
	// (GET /api/derby); picking a lane saves it (POST /api/derby/pick), sets
	// off fireworks, and the board floats back up off the top while the teal
	// over the page fades. A pick can't be changed, so it doesn't come down
	// again that week.
	//
	// Escape, or a click on the page behind, puts it off: it's back the next
	// time they open Home in a new tab, like the boxes that take Home over.
	//
	// A red U flag on a reviewer's picture marks an underdog, whose pickers
	// win the underdog box; last week's winners say so under their arrow.
	import { onMount } from 'svelte';
	import { api, get, peek } from './api.js';
	import board from './assets/derby/board.webp';
	import chalk from './assets/derby/chalk.png';
	import frame from './assets/derby/frame.webp';
	import grass from './assets/derby/grass.webp';

	// onpicked runs with the derby as it is once they've picked.
	let { onpicked } = $props();

	const LATER = 'crossroads.derby.later'; // the week it was put off in
	let derby = $state(peek('/derby') ?? null);
	let later = $state(readLater());
	function readLater() {
		try {
			return sessionStorage.getItem(LATER);
		} catch {
			return null;
		}
	}
	onMount(() => {
		get('/derby')
			.then((d) => (derby = d))
			.catch(() => {}); // Home works without it
	});

	const due = $derived(!!derby?.running && derby.can_pick && !derby.pick && derby.reviewers.length > 0 && later !== derby.week_start);
	const winners = $derived(new Set((derby?.last?.winners ?? []).map((w) => w.id)));
	// "The First", "The Second"… by how many weeks it's been running.
	const ORDINALS = ['First', 'Second', 'Third', 'Fourth', 'Fifth', 'Sixth', 'Seventh', 'Eighth', 'Ninth', 'Tenth', 'Eleventh', 'Twelfth'];
	const edition = $derived.by(() => {
		if (!derby?.running) return '';
		const n = Math.round((new Date(derby.week_start) - new Date(derby.first_week)) / (7 * 24 * 3600 * 1000));
		return ORDINALS[n] ?? `${n + 1}${['th', 'st', 'nd', 'rd'][(n + 1) % 100 > 10 && (n + 1) % 100 < 14 ? 0 : (n + 1) % 10] ?? 'th'}`;
	});

	const still = () => matchMedia('(prefers-reduced-motion: reduce)').matches;

	let dialog;
	let sky; // the fireworks' canvas
	let up = $state(false); // it's on screen, or on its way down
	let leaving = $state(false); // it's floating back up
	let picked = $state(null); // the reviewer whose lane they clicked
	let saved = $state(false);
	let error = $state('');
	let failed = $state({}); // reviewer id → their picture didn't load

	// It waits its turn: a box to open or the profiles prompt goes first.
	$effect(() => {
		if (!due || up) return;
		const lower = () => {
			if (document.querySelector('dialog[open]')) return;
			clearInterval(waiting);
			up = true;
			dialog.showModal();
		};
		const waiting = setInterval(lower, 400);
		lower();
		return () => clearInterval(waiting);
	});

	const FIREWORKS_MS = 1500; // how long they watch before the board goes
	async function pick(reviewer) {
		if (picked) return;
		picked = reviewer;
		error = '';
		try {
			const after = await api('POST', '/derby/pick', { reviewer_id: reviewer.id });
			saved = true;
			if (!still()) fireworks();
			setTimeout(() => leave(after), still() ? 900 : FIREWORKS_MS);
		} catch (e) {
			picked = null;
			error = e.message;
		}
	}

	// The board floats up and the teal fades; the dialog closes once it's gone.
	function leave(after) {
		leaving = true;
		setTimeout(
			() => {
				dialog.close();
				up = leaving = false;
				if (after) {
					derby = after;
					onpicked?.(after);
				}
			},
			still() ? 250 : 1100
		);
	}

	function putOff() {
		if (picked || leaving) return;
		later = derby.week_start;
		try {
			sessionStorage.setItem(LATER, later);
		} catch {
			// it'll come down again on the next visit, which is fine
		}
		leave();
	}

	// Rockets burst over the board for a couple of seconds: sparks fly out,
	// slow, sink and fade.
	const COLOURS = ['#ffd75e', '#ff5a4f', '#ffffff', '#7fb4ff', '#ff9ad5', '#9dff8a'];
	function fireworks() {
		const ctx = sky.getContext('2d');
		const scale = Math.min(devicePixelRatio || 1, 2);
		const w = (sky.width = innerWidth * scale);
		const h = (sky.height = innerHeight * scale);
		const sparks = [];
		const burst = () => {
			const x = w * (0.15 + Math.random() * 0.7);
			const y = h * (0.12 + Math.random() * 0.45);
			const colour = COLOURS[Math.floor(Math.random() * COLOURS.length)];
			const n = 90 + Math.floor(Math.random() * 50);
			for (let i = 0; i < n; i++) {
				const angle = (i / n) * Math.PI * 2 + Math.random() * 0.2;
				const speed = (3.5 + Math.random() * 8.5) * scale;
				sparks.push({ x, y, vx: Math.cos(angle) * speed, vy: Math.sin(angle) * speed, life: 1, fade: 0.012 + Math.random() * 0.012, colour: Math.random() < 0.15 ? '#ffffff' : colour });
			}
		};
		const BURSTS = 9;
		// Three go up at once, and the rest follow.
		for (let i = 0; i < BURSTS; i++) setTimeout(burst, Math.max(0, i - 2) * 230 + Math.random() * 120);
		const started = performance.now();
		let last = started;
		const draw = (now) => {
			const dt = Math.min((now - last) / 16.7, 3);
			last = now;
			ctx.clearRect(0, 0, w, h);
			ctx.globalCompositeOperation = 'lighter';
			for (let i = sparks.length - 1; i >= 0; i--) {
				const s = sparks[i];
				s.vx *= 0.975 ** dt;
				s.vy = s.vy * 0.975 ** dt + 0.07 * scale * dt;
				const px = s.x;
				const py = s.y;
				s.x += s.vx * dt;
				s.y += s.vy * dt;
				s.life -= s.fade * dt;
				if (s.life <= 0) {
					sparks.splice(i, 1);
					continue;
				}
				ctx.globalAlpha = Math.min(1, s.life * 1.6);
				ctx.strokeStyle = s.colour;
				ctx.lineWidth = 3 * scale * Math.max(0.35, s.life);
				ctx.lineCap = 'round';
				ctx.beginPath();
				ctx.moveTo(px - s.vx * 1.5, py - s.vy * 1.5);
				ctx.lineTo(s.x, s.y);
				ctx.stroke();
			}
			if (sparks.length || now - started < BURSTS * 330) requestAnimationFrame(draw);
			else ctx.clearRect(0, 0, w, h);
		};
		requestAnimationFrame(draw);
	}
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<dialog
	class="derby"
	class:leaving
	bind:this={dialog}
	aria-labelledby="derby-title"
	oncancel={(e) => { e.preventDefault(); putOff(); }}
	onclick={(e) => { if (e.target === e.currentTarget || e.target.classList.contains('drop')) putOff(); }}
>
	<div class="veil" aria-hidden="true"></div>
	{#if up && derby?.running}
		<div class="drop">
			<section class="board" style:background-image="url({frame})">
				<div class="turf" style:background-image="url({grass})">
					<header class="sign" style:background-image="url({board})">
						<h2 id="derby-title"><span class="edition">The {edition}</span> <span class="name">CROSSROADS DERBY</span></h2>
					</header>
					<p class="call" aria-live="polite">
						{#if saved}you picked {picked.name}. good luck!{:else}pick one of our lovely reviewers - if they win, you do too!{/if}
					</p>
					{#if error}<p class="callout warn small" role="alert">{error}</p>{/if}
					<ol class="lanes">
						{#each derby.reviewers as r (r.id)}
							<li class="lane" class:chosen={picked?.id === r.id} class:passed={picked && picked.id !== r.id}>
								<button disabled={!!picked} onclick={() => pick(r)} aria-label="Pick {r.name}{r.underdog ? ', an underdog' : ''}{winners.has(r.id) ? ', last week’s winner' : ''}">
									<span class="picture">
										{#if r.slack_id && !failed[r.id]}
											<img src="https://cachet.dunkirk.sh/users/{r.slack_id}/r" alt="" draggable="false" onerror={() => (failed[r.id] = true)} />
										{:else}
											<span class="initial">{r.name.slice(0, 1).toUpperCase()}</span>
										{/if}
										{#if r.underdog}
											<!-- The underdog flag, from the Figma. -->
											<svg class="flag" viewBox="0 0 40 50" aria-hidden="true">
												<line x1="9.4" y1="3" x2="3.9" y2="48" stroke="#360B0D" stroke-width="3" />
												<path transform="translate(7.6 3.4)" d="M27.5621 1.57462C22.8062 3.174 9.23187 1.57462 3.03921 0.575006L0.562149 18.3181C23.7475 22.3166 26.0759 22.0667 26.0759 20.5673L27.5621 1.57462Z" fill="#E31515" stroke="#000" />
												<path transform="translate(14.6 7.4)" fill="#fff" d="M0.195686 0L5.40137 0.743132L5.33163 1.75498L3.96306 1.91502C3.93368 2.02929 3.89372 2.22351 3.84318 2.49766C3.79264 2.77181 3.73056 3.13316 3.65694 3.58173C3.59924 4.01775 3.52711 4.56278 3.44056 5.21682L3.09435 7.83296C2.97895 8.70501 3.00172 9.4487 3.16268 10.064C3.33956 10.6668 3.63966 11.1465 4.06299 11.5031C4.48824 11.8452 5.02272 12.0622 5.66643 12.1541C6.29615 12.244 6.84619 12.1818 7.31654 11.9676C7.78689 11.7534 8.17249 11.3715 8.47332 10.8221C8.77608 10.2582 8.98709 9.52568 9.10634 8.62456L9.39196 6.46624C9.49006 5.725 9.56769 5.0845 9.62486 4.54473C9.68203 4.00497 9.72382 3.58149 9.75022 3.27427C9.77661 2.96706 9.7787 2.78965 9.75648 2.74205L8.3333 2.18348L8.52899 1.18961L13 1.82787L12.9303 2.83971L11.5617 2.99975C11.5419 3.04136 11.5048 3.21377 11.4505 3.51699C11.3961 3.82021 11.3263 4.2397 11.2411 4.77547C11.156 5.31123 11.0644 5.94974 10.9663 6.69098L10.6431 9.13271C10.4873 10.31 10.1527 11.2766 9.63915 12.0326C9.13961 12.7906 8.49715 13.3356 7.71177 13.6678C6.92832 13.9854 6.0538 14.0753 5.08823 13.9374C3.40898 13.6977 2.1761 13.0478 1.3896 11.9878C0.603105 10.9278 0.323336 9.54023 0.550297 7.8252L0.94267 4.86023C1.03115 4.19166 1.10012 3.61657 1.1496 3.13494C1.19908 2.65332 1.23413 2.2807 1.25476 2.01709C1.27731 1.73894 1.28447 1.57707 1.27625 1.53147L0 0.993867L0.195686 0Z" />
											</svg>
										{/if}
									</span>
									<span class="who">
										<span class="reviewer">{r.name}</span>
										<!-- One they wrote themselves is quoted; a stock one isn't. -->
										<span class="tagline" class:own={r.tagline_set}>{r.tagline_set ? `“${r.tagline}”` : `${r.tagline}.`}</span>
									</span>
									<span class="go">PICK</span>
									<svg class="arrow" viewBox="0 0 107.5 36.8198" aria-hidden="true">
										<path fill="#fff" d="M0 18.4099V20.9099H105V18.4099V15.9099H0V18.4099ZM106.768 20.1777C107.744 19.2014 107.744 17.6184 106.768 16.6421L90.8579 0.732233C89.8816 -0.244078 88.2986 -0.244078 87.3223 0.732233C86.346 1.70854 86.346 3.29146 87.3223 4.26777L101.464 18.4099L87.3223 32.552C86.346 33.5283 86.346 35.1113 87.3223 36.0876C88.2986 37.0639 89.8816 37.0639 90.8579 36.0876L106.768 20.1777Z" />
									</svg>
									{#if winners.has(r.id)}<span class="won">last week’s winner</span>{/if}
								</button>
								<img class="chalk" src={chalk} alt="" draggable="false" />
							</li>
						{/each}
					</ol>
				</div>
			</section>
		</div>
	{/if}
	<canvas class="sky" bind:this={sky} aria-hidden="true"></canvas>
</dialog>

<style>
	/* One Figma pixel of the 899-wide board: the page's scale, but no
	   smaller than reads well unless the window is too narrow to fit it. */
	.derby {
		--du: min(max(min(100vw, 2200px) / 1728, 0.62px), (100vw - 24px) / 899);
		position: fixed;
		inset: 0;
		width: 100vw;
		max-width: none;
		height: 100dvh;
		max-height: none;
		margin: 0;
		padding: 0;
		overflow: hidden auto;
		overscroll-behavior: contain;
		color: #fff;
		background: none;
		border: 0;
		font-family: 'Crimson Pro', Georgia, serif;
	}
	.derby::backdrop { background: none; }
	/* The teal over the page behind, thinnest in the middle. */
	.veil {
		position: fixed;
		inset: 0;
		background: radial-gradient(ellipse at center, rgb(111 167 191 / 0.2), rgb(79 118 135 / 0.62) 90%, rgb(79 118 135 / 0.66));
		animation: veil-in 0.5s ease-out both;
		pointer-events: none;
	}
	.leaving .veil { animation: veil-out 0.9s ease-in 0.15s both; }
	@keyframes veil-in { from { opacity: 0; } }
	@keyframes veil-out { to { opacity: 0; } }
	.sky { position: fixed; inset: 0; width: 100%; height: 100%; pointer-events: none; }

	/* The board comes down from above the window, settles with a little
	   swing past where it hangs, and floats back up when they've picked. */
	.drop {
		position: relative;
		display: flex;
		justify-content: center;
		min-height: 100%;
		box-sizing: border-box;
		padding: calc(113 * var(--du)) 12px calc(80 * var(--du));
		animation: lower 0.95s cubic-bezier(0.3, 1.25, 0.5, 1) 0.1s both;
	}
	.leaving .drop { animation: float-up 1.05s cubic-bezier(0.5, 0, 0.85, 0.4) both; }
	@keyframes lower { from { translate: 0 calc(-100% - 100dvh); } }
	@keyframes float-up {
		15% { translate: 0 calc(14 * var(--du)); }
		to { translate: 0 calc(-100% - 100dvh); }
	}

	.board {
		flex: none;
		align-self: flex-start;
		width: calc(899 * var(--du));
		box-sizing: border-box;
		padding: calc(21 * var(--du)) calc(24 * var(--du));
		background: #2b2118 center / cover;
		border-radius: calc(24 * var(--du));
		box-shadow: inset 0 0 0 1px rgb(0 0 0 / 0.35), 0 calc(30 * var(--du)) calc(80 * var(--du)) rgb(0 0 0 / 0.55);
	}
	.turf {
		padding: calc(22 * var(--du)) calc(84 * var(--du)) calc(85 * var(--du)) calc(72 * var(--du));
		background: #5cc03c center / cover;
		border: calc(15 * var(--du)) solid #382b1e;
		border-radius: calc(24 * var(--du));
	}
	.sign {
		display: grid;
		place-items: center;
		width: calc(699 * var(--du));
		height: calc(140 * var(--du));
		margin-left: calc(-11 * var(--du));
		background: #6b3a22 center / cover;
	}
	.sign h2 { display: grid; justify-items: center; margin: 0; font-weight: 400; line-height: 1; text-align: center; }
	.edition, .sign .name { color: transparent; background-clip: text; -webkit-background-clip: text; }
	.edition { font-size: calc(40 * var(--du)); background-image: linear-gradient(to top, #b8b8b8, #fff); }
	.sign .name { margin-top: calc(4 * var(--du)); font-size: calc(65 * var(--du)); background-image: linear-gradient(to top, #4c63f5, #fff 55%); }
	.call {
		margin: calc(-2 * var(--du)) calc(-40 * var(--du)) 0;
		color: #000;
		font-size: calc(30 * var(--du));
		font-style: italic;
		font-weight: 600;
		line-height: calc(44 * var(--du));
		text-align: center;
	}
	.callout { margin: 0 0 calc(8 * var(--du)); }

	.lanes { margin: 0; padding: 0; list-style: none; }
	.lane { transition: opacity 0.3s; }
	.lane.passed { opacity: 0.45; }
	.lane button {
		position: relative;
		display: grid;
		/* picture, name and tagline, a gap, PICK, a gap, the arrow */
		grid-template-columns: calc(81 * var(--du)) calc(278 * var(--du)) calc(66 * var(--du)) calc(81 * var(--du)) calc(38 * var(--du)) calc(105 * var(--du));
		align-items: center;
		width: 100%;
		height: calc(81 * var(--du));
		margin-top: calc(11.5 * var(--du));
		padding: 0;
		color: inherit;
		font: inherit;
		text-align: center;
		background: none;
		border: 0;
		border-radius: calc(12 * var(--du));
		cursor: pointer;
	}
	.lane button:disabled { cursor: default; }
	.lane button:focus-visible { outline: 3px solid #fff; outline-offset: calc(6 * var(--du)); }
	.picture { position: relative; width: calc(81 * var(--du)); height: calc(81 * var(--du)); }
	.picture img, .initial { display: block; width: 100%; height: 100%; border-radius: 50%; object-fit: cover; }
	.initial { display: grid; place-items: center; font-size: calc(40 * var(--du)); background: #382b1e; }
	.flag { position: absolute; left: calc(62 * var(--du)); top: calc(38 * var(--du)); width: calc(40 * var(--du)); height: calc(50 * var(--du)); overflow: visible; }
	.who { display: grid; justify-items: center; min-width: 0; }
	.reviewer { max-width: 100%; overflow: hidden; font-size: calc(36 * var(--du)); line-height: calc(38 * var(--du)); white-space: nowrap; text-overflow: ellipsis; }
	.tagline { max-width: 100%; overflow: hidden; font-size: calc(30 * var(--du)); font-style: italic; font-weight: 500; line-height: calc(34 * var(--du)); white-space: nowrap; text-overflow: ellipsis; }
	.tagline.own { font-size: calc(25 * var(--du)); }
	.go { grid-column: 4; font-size: calc(40 * var(--du)); font-style: italic; font-weight: 500; text-align: left; }
	.arrow { grid-column: 6; width: calc(107.5 * var(--du)); height: calc(36.8 * var(--du)); transition: translate 0.2s ease-out; }
	.lane button:not(:disabled):hover .arrow, .lane button:focus-visible .arrow { translate: calc(14 * var(--du)) 0; }
	.lane button:not(:disabled):hover .go, .lane.chosen .go { text-decoration: underline; text-underline-offset: 0.12em; }
	.won {
		position: absolute;
		right: calc(-17 * var(--du));
		top: calc(62 * var(--du));
		color: #f3eaa7;
		font-size: calc(24 * var(--du));
		font-style: italic;
		font-weight: 500;
		line-height: 1;
		white-space: nowrap;
	}
	.chalk { display: block; width: calc(100% + 17 * var(--du)); max-width: none; height: calc(23 * var(--du)); margin: calc(18.5 * var(--du)) 0 0 calc(-8 * var(--du)); pointer-events: none; }

	@media (prefers-reduced-motion: reduce) {
		.drop, .leaving .drop { animation: veil-in 0.25s ease-out both; }
		.leaving .drop { animation-name: veil-out; }
		.leaving .veil { animation-duration: 0.25s; animation-delay: 0s; }
		.arrow { transition: none; }
	}
</style>
