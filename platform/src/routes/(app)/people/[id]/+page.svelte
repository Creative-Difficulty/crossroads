<script>
	// Someone's profile (GET /api/people/{id}), from the Figma frame "proflile
	// blockout": a boxcar with their picture, name and a few numbers on its
	// side and the special stamps they've collected pinned to a corkboard;
	// under it their projects as postcards, one large in the middle with its
	// neighbours either side, and under that the ships of the one in the
	// middle. Nothing private: approved ships (and one in review) but not
	// feedback, Hackatime or their ticket balance, and the name they go by
	// rather than their full name (backend/api/people.go).
	//
	// On the boxcar, under their name, a box they fill with their own HTML and
	// CSS (ProfileBox.svelte), which anyone else can report.
	//
	// Laid out at the frame's 1728px and scaled down with the window. Narrower
	// than WIDE, it's a plain column instead. Picking another project slides
	// the postcards along.
	import { onMount, tick, untrack } from 'svelte';
	import { fly } from 'svelte/transition';
	import { cubicOut, cubicIn } from 'svelte/easing';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { api, get, peek, uploadImage } from '#lib/api.js';
	import ProjectPostcard from '#lib/ProjectPostcard.svelte';
	import ShipPostcard from '#lib/ShipPostcard.svelte';
	import ProfileBox from '#lib/ProfileBox.svelte';
	import boxcar from '#lib/assets/profile/boxcar.webp';
	// The track and gravel are the Home train's (FeaturedTrain.svelte): the
	// Figma's profile "foreground" is the same layers, moved.
	import tie from '#lib/assets/rail/tie.webp';
	import rail from '#lib/assets/rail/rail.webp';
	import gravel from '#lib/assets/featured/gravel.webp';
	import gravelMask from '#lib/assets/featured/gravel-mask.svg';
	import gravelMaskTall from '#lib/assets/featured/gravel-mask-tall.svg';
	import corkboard from '#lib/assets/profile/corkboard.webp';
	import paper from '#lib/assets/profile/paper.webp';
	import { hours, date } from '#lib/format.js';

	// What other people see of a project's status. A ship that wasn't
	// approved isn't anyone else's business, so there's no "Rejected".
	const STATUSES = {
		approved: { label: 'Approved', tone: 'good' },
		in_review: { label: 'In review', tone: 'info' },
		building: { label: 'Building', tone: '' }
	};
	const SHIP_LABELS = { approved: 'Approved', in_review: 'In review' };
	const plural = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;

	// The Figma frame's sizes, in its pixels.
	const FRAME = 1728;
	const WIDE = 1100; // narrower than this, the plain column
	const CARD = 1162; // a project postcard as it's drawn, scaled from that
	const SHIP = { w: 780, h: 424 }; // a ship postcard, likewise
	// Where the corkboard's stamps are pinned (0-1 across and down it), for
	// up to six stamps (more are laid out by spot()).
	const PINS = [
		[0.2, 0.3], [0.52, 0.24], [0.82, 0.32],
		[0.26, 0.74], [0.56, 0.72], [0.82, 0.76]
	];

	const path = $derived(`/people/${page.params.id}`);
	let person = $state(null);
	let error = $state('');
	let failedPics = $state({}); // ids of people whose Slack picture didn't load

	// The window's width, less its scrollbar: the stage spans all of it.
	let vw = $state(FRAME);
	onMount(() => {
		const measure = () => (vw = document.documentElement.clientWidth);
		measure();
		addEventListener('resize', measure);
		return () => removeEventListener('resize', measure);
	});
	const wide = $derived(vw >= WIDE);
	const k = $derived(Math.min(1, vw / FRAME));
	// A box w×h in the frame's pixels, holding something drawn `natural` px
	// wide and scaled to fit it.
	const size = (w, h) => `width: ${w * k}px; height: ${h * k}px`;
	const fit = (w, natural) => `width: ${natural}px; scale: ${(w * k) / natural}`;

	// ?project= picks which project is in the middle (the featured train on
	// Home links here like that); otherwise their newest.
	const picked = $derived(Number(page.url.searchParams.get('project')) || null);
	const at = $derived.by(() => {
		const i = person?.projects.findIndex((pr) => pr.id === picked) ?? -1;
		return i < 0 ? 0 : i;
	});
	const shown = $derived(person?.projects[at]);
	const before = $derived(person?.projects[at - 1]); // newer
	const after = $derived(person?.projects[at + 1]); // older
	let dir = $state(1); // which way the last pick moved: 1 to an older project
	// Picking another project: its ships go back up behind the postcard,
	// then the postcards slide along, then the new one's ships come down from
	// behind it (wide only; narrow, it's straight away).
	const LIFT = 90; // the postcards start sliding halfway through the ships going up
	let lifting = false;
	async function show(project) {
		dir = person.projects.indexOf(project) > at ? 1 : -1;
		if (wide && !still && shipsOf !== null) {
			if (lifting) return;
			lifting = true;
			shipsOf = null;
			await new Promise((done) => setTimeout(done, LIFT));
			lifting = false;
		}
		goto(`?project=${project.id}`, { replace: true, reset: false });
	}
	// Whose ships are down: the middle project's, a moment after it got there.
	let shipsOf = $state(null);
	// While the train takes them to someone else, their postcards are tucked
	// up behind their car, and the next person's come down from behind theirs.
	let tucked = $state(false);
	// First the ones either side slide in behind the middle one, so it's only
	// that one that goes up; the next person's slide out from behind theirs
	// once it's down.
	let gathered = $state(false);
	let landing = false; // the next person's ships wait for their postcards
	const shownId = $derived(shown?.id);
	$effect(() => {
		const id = shownId;
		if (id == null) return;
		untrack(() => (shipsOf = null));
		// Coming in on the train, they wait for the postcards to come down first.
		const t = setTimeout(() => (shipsOf = id), still ? 0 : landing ? 480 : 110);
		return () => clearTimeout(t);
	});
	// A ship coming down from behind the middle postcard, or going back up:
	// it starts (or ends) with its bottom at the postcard's, so it's hidden
	// behind it. The ones lower down go further, a little after.
	function fromBehind(node, { i, up = false }) {
		const travel = (52.8 + i * (211.46 + 52.5) + 211.46) * k;
		return {
			delay: up ? i * 20 : i * 50,
			duration: still ? 0 : up ? 170 : 260 + i * 40,
			easing: up ? cubicIn : cubicOut,
			css: (t) => `transform: translateY(${-(1 - t) * travel}px)`
		};
	}

	// Where a project sits in the carousel, by how far it is from the middle:
	// its width, its centre across from the middle's and its top, in the
	// frame's px. Two along it's out of sight, ready to slide in.
	function slot(d) {
		const far = Math.abs(d);
		if (far === 0) return { w: 745.15, x: 0, y: 0 };
		return { w: 425.29, x: Math.sign(d) * (far === 1 ? 621.42 : 1082.91), y: 87.4 };
	}
	// gathered: in behind the middle one, at its own size (see gathered).
	function place(d, gathered = false) {
		const s = slot(d);
		if (gathered) s.x = 0;
		return `width: ${CARD}px; transform: translate(${(s.x - s.w / 2) * k}px, ${s.y * k}px) scale(${(s.w * k) / CARD})`;
	}
	// Nothing slides or fades for people who'd rather things didn't move.
	let still = $state(false);
	onMount(() => (still = matchMedia('(prefers-reduced-motion: reduce)').matches));
	const motion = (params) => ({ ...params, duration: still ? 0 : params.duration });

	// Their box: editing it (their own) and reporting it (anyone else's).
	const STARTER = `<style>
  h2 { margin: 0 0 4px; font-size: 20px; }
  p { margin: 0; }
</style>
<h2>Hello World</h2>
<p>Write anything here with HTML and CSS.</p>`;
	let editor = $state(); // the editing <dialog>
	let draft = $state('');
	let saving = $state(false);
	let boxError = $state('');
	function edit() {
		draft = person.profile_html || STARTER;
		boxError = '';
		editor.showModal();
	}
	async function saveBox(e) {
		e.preventDefault();
		saving = true;
		boxError = '';
		try {
			person.profile_html = (await api('PUT', '/me/profile-box', { html: draft })).html;
			editor.close();
		} catch (err) {
			boxError = err.message;
		} finally {
			saving = false;
		}
	}
	// Pictures in the box have to come from Crossroads' own uploads (the box
	// loads nothing from other sites), so the editor uploads them and writes
	// the <img> in where the cursor is.
	let source = $state(); // the editor's <textarea>
	let picker = $state(); // its hidden file input
	let uploading = $state(false);
	async function addPicture(file) {
		if (!file) return;
		boxError = '';
		if (!['image/png', 'image/jpeg', 'image/gif', 'image/webp'].includes(file.type)) return (boxError = 'Use a PNG, JPEG, GIF or WebP image.');
		if (file.size > 5 * 1024 * 1024) return (boxError = 'That image is too big. The limit is 5 MB.');
		uploading = true;
		try {
			const tag = `<img src="${await uploadImage(file)}" alt="">`;
			const at = source?.selectionStart ?? draft.length;
			draft = draft.slice(0, at) + tag + draft.slice(source?.selectionEnd ?? at);
		} catch (err) {
			boxError = err.message;
		} finally {
			uploading = false;
			picker.value = '';
		}
	}
	// The corkboard: every special stamp in their box (none if they haven't
	// any), each its own item at its own tilt (backend/api/people.go). Ones
	// they've moved are where they put them (backend/api/profilebox.go); the
	// rest are at default spots: the PINS for a few, a scattered grid for
	// more, with the stamps smaller the more there are. Their own, they can
	// drag them about (or move them with the arrow keys); the one moved goes
	// on top, and the layout's saved as they go.
	function spot(i, n, id) {
		if (n <= PINS.length) return PINS[i];
		const cols = Math.ceil(Math.sqrt(n * 1.4));
		const rows = Math.ceil(n / cols);
		const jitter = ((Math.imul(id, 40503) >>> 0) % 100) / 100 - 0.5;
		return [0.1 + (0.8 * ((i % cols) + 0.5 + jitter * 0.3)) / cols, 0.12 + (0.76 * (Math.floor(i / cols) + 0.5)) / rows];
	}
	function layout(who) {
		const n = who.collection.length;
		const stamps = new Map(who.collection.map((st) => [st.id, st]));
		const placed = who.corkboard.filter((p) => stamps.has(p.stamp_id));
		const unplaced = who.collection
			.filter((st) => !placed.some((p) => p.stamp_id === st.id))
			.map((st) => {
				const [x, y] = spot(who.collection.indexOf(st), n, st.id);
				return { stamp_id: st.id, x, y };
			});
		// The ones they haven't moved underneath, then theirs in the order they moved them.
		return [...unplaced, ...placed].map((p) => ({ ...p, stamp: stamps.get(p.stamp_id) }));
	}
	const board = $derived(person ? layout(person) : []);
	// Stamps get smaller as the board fills up.
	const sizeFor = (count) => Math.round(Math.max(34, Math.min(66, 66 * Math.sqrt(PINS.length / Math.max(1, count)))));
	const stampSize = $derived(sizeFor(board.length));
	let cork = $state(); // the board, for working out where a stamp's dragged to
	let dragging = $state(null); // { stamp_id, x, y, dx, dy } while one's dragged
	let boardError = $state('');
	let saveTimer;
	const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));
	const round = (v) => Math.round(v * 1000) / 1000;
	function onBoard(e) {
		const r = cork.getBoundingClientRect();
		return [(e.clientX - r.left) / r.width, (e.clientY - r.top) / r.height];
	}
	function grab(pin, e) {
		if (e.button !== 0) return;
		e.preventDefault();
		e.currentTarget.setPointerCapture(e.pointerId);
		const [x, y] = onBoard(e);
		dragging = { stamp_id: pin.stamp_id, x: pin.x, y: pin.y, dx: x - pin.x, dy: y - pin.y };
	}
	function drag(e) {
		if (!dragging) return;
		const [x, y] = onBoard(e);
		dragging.x = clamp(x - dragging.dx, 0.1, 0.9);
		dragging.y = clamp(y - dragging.dy, 0.12, 0.88);
	}
	function drop(pin) {
		if (!dragging) return;
		const { x, y } = dragging;
		dragging = null;
		pinAt(pin, x, y);
	}
	function nudge(pin, e) {
		const step = e.shiftKey ? 0.1 : 0.03;
		const moves = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] };
		if (!moves[e.key]) return;
		e.preventDefault();
		pinAt(pin, clamp(pin.x + moves[e.key][0], 0.1, 0.9), clamp(pin.y + moves[e.key][1], 0.12, 0.88));
	}
	function pinAt(pin, x, y) {
		const plain = ({ stamp_id, x, y }) => ({ stamp_id, x, y });
		const others = board.filter((p) => p.stamp_id !== pin.stamp_id).map(plain);
		person.corkboard = [...others, { stamp_id: pin.stamp_id, x: round(x), y: round(y) }];
		clearTimeout(saveTimer);
		saveTimer = setTimeout(saveBoard, 300);
	}
	async function saveBoard() {
		boardError = '';
		try {
			await api('PUT', '/me/corkboard', { pins: person.corkboard });
		} catch (err) {
			boardError = err.message;
		}
	}

	// Stars: anyone can give someone else's profile one, and take it back.
	// It's shown at once, and put back if the server says no.
	let starring = $state(false);
	async function toggleStar() {
		if (starring || !person || person.mine) return;
		const p = person;
		const want = !p.starred;
		starring = true;
		p.starred = want;
		p.stars += want ? 1 : -1;
		try {
			const out = await api('PUT', `/people/${p.id}/star`, { starred: want });
			p.stars = out.stars;
			p.starred = out.starred;
		} catch {
			p.starred = !want;
			p.stars += want ? -1 : 1;
		} finally {
			starring = false;
		}
	}

	let reporter = $state(); // the reporting <dialog>
	let reason = $state('');
	let reported = $state(false);
	let reportError = $state('');
	function openReport() {
		reason = '';
		reportError = '';
		reported = false;
		reporter.showModal();
	}
	async function sendReport(e) {
		e.preventDefault();
		reportError = '';
		try {
			await api('POST', `${path}/report`, { reason });
			reported = true;
		} catch (err) {
			reportError = err.message;
		}
	}

	// ---- The train ----
	// Their boxcar is coupled between blank ones, and two along either way is
	// the next person's: someone random, picked and loaded ahead, so it's
	// theirs already as it comes. The train can be dragged, thrown or swiped
	// sideways, as the one on Home can: pulled far enough, or with a blank car
	// clicked, it rolls two cars along, past a blank one, and stops with the
	// next person's car in the middle; then it's their profile, with the same
	// cars about it as before. Short of that it rolls back. It doesn't roll on
	// its own: their profile would roll away.
	const NEIGHBOURS = [-3, -2, -1, 1, 2, 3];
	// Quoted: Vite inlines the small SVG masks as data: URLs.
	const scenery = `--gravel: url("${gravel}"); --mask: url("${gravelMask}"); --mask-tall: url("${gravelMaskTall}")`;
	const pitch = $derived((1023 + 26) * k); // a car and its coupling, px
	let shift = $state(0); // px the train has moved; negative is left
	let visiting = $state(false);
	let nobodyElse = $state(false);
	let next = $state(null); // the next person's profile, once it's loaded
	// Picks and loads the next person whenever the profile changes.
	function pickNext(from) {
		return api('GET', `/people/random?not=${from}`)
			.then(({ id }) => get(`/people/${id}`))
			.then((who) => {
				if (person?.id === from) next = who;
				return who;
			});
	}
	const personId = $derived(person?.id);
	$effect(() => {
		const from = personId;
		if (from == null || !wide) return;
		untrack(() => {
			next = null;
			nobodyElse = false;
			pickNext(from).catch(() => {
				if (person?.id === from) nobodyElse = true;
			});
		});
	});
	let rolling = 0; // the frame of the roll under way, if any
	// Rolls the train to `to` px, easing in and out.
	function rollTo(to) {
		cancelAnimationFrame(rolling);
		const from = shift;
		const ms = still ? 0 : 250 + Math.min(2, Math.abs(to - from) / pitch) * 300;
		return new Promise((done) => {
			const start = performance.now();
			const step = (now) => {
				const t = ms ? Math.min(1, (now - start) / ms) : 1;
				shift = from + (to - from) * (t < 0.5 ? 4 * t ** 3 : 1 - (-2 * t + 2) ** 3 / 2);
				if (t < 1) rolling = requestAnimationFrame(step);
				else done();
			};
			rolling = requestAnimationFrame(step);
		});
	}
	// Rolls the next person's car in from that way (1 is from the right).
	async function visitSomeone(way) {
		if (visiting) return;
		if (nobodyElse) return rollTo(0);
		visiting = true;
		// The ships go up behind the middle postcard and the others slide in
		// behind it; then it goes up behind the car.
		shipsOf = null;
		gathered = true;
		tucked = true;
		try {
			const who = next ?? (await pickNext(person.id));
			await rollTo(-2 * way * pitch);
			landing = true;
			// Where you are on the page stays put: it's the train that's moved.
			await goto(`/people/${who.id}`, { reset: false });
			await tick();
			// The same cars about it as before: now theirs is the one in the middle.
			shift = 0;
			tucked = false;
			if (!still) await new Promise((done) => setTimeout(done, 380)); // till it's down
		} catch {
			nobodyElse = true;
			await rollTo(0);
			if (shown) shipsOf = shown.id;
		} finally {
			tucked = false;
			gathered = false;
			landing = false;
			visiting = false;
		}
	}
	// Let go: on to the next car if it was pulled a quarter of the way there,
	// or thrown that way; otherwise back.
	function release(v = 0) {
		const goes = Math.abs(shift) > pitch / 4 || Math.abs(v) > 700;
		const way = Math.sign(Math.abs(shift) > pitch / 4 ? shift : v);
		if (goes && way) visitSomeone(-way);
		else rollTo(0);
	}

	let trainDrag = $state(null); // { id, start, last, at, moved, v }
	let dragged = false; // a drag ends with a click; that one isn't
	function trainDown(e) {
		if (visiting || trainDrag || (e.pointerType === 'mouse' && e.button !== 0)) return;
		// Not from the things on their car that do something of their own.
		if (e.target.closest('header.banner button, header.banner a, header.banner iframe, header.banner .cork-stamps')) return;
		cancelAnimationFrame(rolling);
		trainDrag = { id: e.pointerId, start: e.clientX, last: e.clientX, at: performance.now(), moved: false, v: 0 };
	}
	function trainMove(e) {
		if (trainDrag?.id !== e.pointerId) return;
		const dx = e.clientX - trainDrag.last;
		if (!trainDrag.moved && Math.abs(e.clientX - trainDrag.start) > 6) {
			trainDrag.moved = true;
			e.currentTarget.setPointerCapture(e.pointerId);
		}
		if (!trainDrag.moved) return;
		const now = performance.now();
		trainDrag.v = trainDrag.v * 0.6 + (dx / (Math.max(now - trainDrag.at, 1) / 1000)) * 0.4;
		trainDrag.last = e.clientX;
		trainDrag.at = now;
		shift = Math.max(-pitch * 1.2, Math.min(pitch * 1.2, shift + dx));
	}
	function trainUp(e) {
		if (trainDrag?.id !== e.pointerId) return;
		const { moved, at, v } = trainDrag;
		trainDrag = null;
		if (!moved) return;
		dragged = true;
		release(performance.now() - at < 80 ? v : 0);
	}
	function trainClick(e) {
		if (!dragged) return;
		dragged = false;
		e.preventDefault();
		e.stopPropagation();
	}
	// A sideways trackpad swipe pulls it too, and lets go when the swipe stops.
	let swipeEnd;
	function trainWheel(e) {
		if (visiting || e.ctrlKey || Math.abs(e.deltaX) <= Math.abs(e.deltaY)) return;
		e.preventDefault();
		cancelAnimationFrame(rolling);
		shift = Math.max(-pitch * 1.2, Math.min(pitch * 1.2, shift - e.deltaX * (e.deltaMode === 1 ? 16 : 1)));
		clearTimeout(swipeEnd);
		swipeEnd = setTimeout(() => release(), 160);
	}

	$effect(() => {
		const p = path;
		person = peek(p) ?? null;
		error = '';
		get(p)
			.then((data) => {
				if (p === path) person = data;
			})
			.catch((e) => {
				if (p === path) error = e.message;
			});
	});
</script>

<svelte:head><title>{person ? `${person.name} on Crossroads` : 'Crossroads'}</title></svelte:head>

{#snippet picture(cls, p = person)}
	{#if p.slack_id && !failedPics[p.id]}
		<img class="picture {cls}" src="https://cachet.dunkirk.sh/users/{p.slack_id}/r" alt="" draggable="false" onerror={() => (failedPics[p.id] = true)} />
	{:else}
		<span class="picture initial {cls}" aria-hidden="true">{p.name.slice(0, 1)}</span>
	{/if}
{/snippet}

{#snippet facts(p = person)}
	<p class="facts">Tickets: {p.tickets_earned} | {hours(p.approved_seconds)} approved | {plural(p.projects.length, 'project')}</p>
{/snippet}

<!-- How many stars they have, and the viewer's to give: on their own
     profile, only the count. -->
{#snippet star(p, cls, onclick)}
	{@const label = `${p.stars} ${p.stars === 1 ? 'star' : 'stars'}`}
	{#if p.mine}
		<span class="{cls} mine" title="Stars other people gave your profile"><span aria-hidden="true">★</span> {p.stars}<span class="visually-hidden">{p.stars === 1 ? ' star' : ' stars'}</span></span>
	{:else}
		<button type="button" class={cls} class:on={p.starred} aria-pressed={p.starred} aria-label="Star {p.name}'s profile ({label})" title={p.starred ? 'Take your star back' : 'Give them a star'} {onclick}><span aria-hidden="true">{p.starred ? '★' : '☆'}</span> {p.stars}</button>
	{/if}
{/snippet}

{#snippet box(p = person)}
	<div class="box" style="background-image: url({paper})">
		{#if p.profile_html}
			<ProfileBox html={p.profile_html} title="{p.name}'s box" />
		{:else if p.mine}
			<p class="box-empty">This box is yours: fill it with HTML and CSS.</p>
		{/if}
		{#if p.mine}<button type="button" class="box-edit" onclick={edit}>Edit</button>{/if}
	</div>
{/snippet}

<!-- What's on someone's boxcar: who they are on the left, past the door their
     stamps. live is the one whose profile this is; the other is the next
     person's, on the car the train brings in, drawn just the same so it's
     already theirs when it stops in the middle. -->
{#snippet face(p, live)}
	{@const pins = live ? board : layout(p)}
	<img class="car" src={boxcar} alt="" draggable="false" />
	{@render picture('on-car', p)}
	<h1 class="name" class:long={p.name.length > 8} class:longer={p.name.length > 14}>{p.name}</h1>
	<div class="on-car-facts">{@render facts(p)}</div>
	<div class="on-car-box">{@render box(p)}</div>
	{@render star(p, 'star', live ? toggleStar : undefined)}
	{#if !p.mine}<button type="button" class="report" onclick={live ? openReport : undefined}>Report</button>{/if}
	<div class="cork" {@attach (el) => { if (live) cork = el; }} style="background-image: url({corkboard}); --stamp: {live ? stampSize : sizeFor(pins.length)}px">
		<!-- The stamps, clipped to the inner panel: past its edge they're behind the frame. -->
		<div class="cork-stamps">
		{#each pins as pin (pin.stamp_id)}
			{@const here = live && dragging?.stamp_id === pin.stamp_id ? dragging : pin}
			{#if live && p.mine}
				<button
					type="button"
					class="pinned movable"
					class:held={dragging?.stamp_id === pin.stamp_id}
					style="left: {here.x * 100}%; top: {here.y * 100}%; rotate: {pin.stamp.rotation}deg"
					onpointerdown={(e) => grab(pin, e)}
					onpointermove={drag}
					onpointerup={() => drop(pin)}
					onpointercancel={() => (dragging = null)}
					onkeydown={(e) => nudge(pin, e)}
					aria-label="{pin.stamp.type.name} stamp. Drag it, or use the arrow keys, to move it."
					title="{pin.stamp.type.name}: drag to move"
				><img src={pin.stamp.type.image_url} alt="" draggable="false" /></button>
			{:else}
				<img class="pinned" src={pin.stamp.type.image_url} alt="{pin.stamp.type.name} stamp" title={pin.stamp.type.name} draggable="false" style="left: {pin.x * 100}%; top: {pin.y * 100}%; rotate: {pin.stamp.rotation}deg" />
			{/if}
		{/each}
		</div>
		{#if live && boardError}<span class="cork-error" role="alert">{boardError}</span>{/if}
	</div>
{/snippet}

{#snippet card(project, heading)}
	<ProjectPostcard {project} status={STATUSES[project.status] ?? STATUSES.building} stamps={project.stamps} {heading} headingId={heading === 'h2' ? `project-${project.id}` : undefined} />
{/snippet}

{#snippet ship(s)}
	<ShipPostcard id={s.id} number={s.number} status={s.status} label={SHIP_LABELS[s.status]} hours={s.approved_seconds != null ? hours(s.approved_seconds) : null} when={s.approved_at ?? s.shipped_at}>
		{#if s.status === 'approved'}
			<p class="note">Approved: {hours(s.approved_seconds)} of building.</p>
			<span class="sign">A Crossroads reviewer</span>
		{:else}
			<p class="note">Shipped, and waiting for a reviewer to try it.</p>
		{/if}
		{#snippet lines()}
			<div><dt>Status</dt><dd>{SHIP_LABELS[s.status]}</dd></div>
			{#if s.approved_seconds != null}<div><dt>Approved</dt><dd>{hours(s.approved_seconds)}</dd></div>{/if}
			<div><dt>Shipped</dt><dd>{date(s.shipped_at)}</dd></div>
			{#if s.approved_at}<div><dt>Signed off</dt><dd>{date(s.approved_at)}</dd></div>{/if}
		{/snippet}
	</ShipPostcard>
{/snippet}

{#if error}
	<p class="callout warn">{error}</p>
{:else if !person}
	<div class="ghost-head" role="status"><span class="visually-hidden">Loading their projects…</span></div>
{:else}
	{#if wide}
		<div class="stage" style="width: {vw}px; margin-inline: calc(50% - {vw / 2}px); --k: {k}">
			<!-- The track the train stands on, and the gravel under it, all the way across. -->
			<div class="trackside" aria-hidden="true" style={scenery}>
				<div class="track-run" style="--tie: url({tie}); --rail: url({rail})"></div>
				<div class="gravel front-1"></div>
				<div class="gravel front-2"></div>
				<div class="gravel front-3"></div>
			</div>

			<!-- svelte-ignore a11y_no_static_element_interactions -->
			<div
				class="train"
				class:dragging={trainDrag?.moved}
				style="{size(1023, 349)}; translate: {shift}px 0"
				onpointerdown={trainDown}
				onpointermove={trainMove}
				onpointerup={trainUp}
				onpointercancel={trainUp}
				onclickcapture={trainClick}
				onwheel={trainWheel}
				ondragstart={(e) => e.preventDefault()}
			>
			<!-- Blank boxcars coupled to theirs: off to someone random. -->
			{#each NEIGHBOURS.filter((n) => !(next && Math.abs(n) === 2)) as n (n)}
				<button
					type="button"
					class="neighbour"
					style="{size(1023, 349)}; left: {n * pitch}px"
					onclick={() => visitSomeone(Math.sign(n))}
					disabled={visiting || nobodyElse}
					aria-label={Math.abs(n) === 1 ? 'Visit someone random' : undefined}
					tabindex={Math.abs(n) === 1 ? undefined : -1}
					aria-hidden={Math.abs(n) === 1 ? undefined : 'true'}
				>
					<span class="design" style="{fit(1023, 1023)}; height: 349px">
						<img class="car" src={boxcar} alt="" draggable="false" />
						<span class="coupler before" aria-hidden="true"></span>
						<span class="coupler after" aria-hidden="true"></span>
					</span>
				</button>
			{/each}

			<!-- The next person's car, two along either way, past a blank one. -->
			{#if next}
				{#each [-2, 2] as n (n)}
					<div class="banner incoming" style="{size(1023, 349)}; left: {n * pitch}px" inert aria-hidden="true">
						<div class="design" style="{fit(1023, 1023)}; height: 349px">{@render face(next, false)}</div>
					</div>
				{/each}
			{/if}

			<header class="banner" style={size(1023, 349)}>
				<div class="design" style="{fit(1023, 1023)}; height: 349px">{@render face(person, true)}</div>
			</header>
			</div>

			{#if shown}
				<!-- Their projects: the one picked in the middle, its neighbours either side. -->
				<section class="carousel" aria-label="{person.name}'s projects" style="height: {407.2 * k}px; margin-top: {52 * k}px">
					<!-- Along with the train, sideways; up behind their car, or down from it. -->
					<div class="ride" style="translate: {shift}px 0"><div class="deck" class:tucked class:late={person.projects.length > 1} class:still>
					{#each person.projects as project, i (project.id)}
						{@const d = i - at}
						{#if Math.abs(d) <= 2}
							<div class="slot" class:middle={d === 0} class:gone={Math.abs(d) === 2} style={place(d, gathered)}>
								<div inert={d !== 0}>{@render card(project, d === 0 ? 'h2' : 'h3')}</div>
								{#if Math.abs(d) === 1}<button type="button" class="show" onclick={() => show(project)} aria-label="Show {project.name}"></button>{/if}
							</div>
						{/if}
					{/each}
					</div></div>
				</section>
				{#if person.mine}
					<p class="open" class:tucked style="translate: {shift}px 0"><a class="btn ghost small" href="/projects/{shown.id}">Open {shown.name}</a></p>
				{/if}

				<section class="ships" aria-label="Ships of {shown.name}" style="margin-top: {52.8 * k}px; padding-bottom: {198 * k}px; translate: {shift}px 0">
					<!-- Behind the postcards (see fromBehind), the higher ones over the lower. -->
					<div class="ship-list" style="gap: {52.5 * k}px">
						{#if shipsOf === shown.id}
							{#each shown.ships as s, i (s.id)}
								<div class="ship" style="{size(389, 211.46)}; z-index: {shown.ships.length - i}" in:fromBehind|global={{ i }} out:fromBehind|global={{ i, up: true }}>
									<div class="design" style={fit(389, SHIP.w)}>{@render ship(s)}</div>
								</div>
							{:else}
								<p class="none" in:fly|global={motion({ y: 12, duration: 300 })}>{shown.name} hasn't shipped yet.</p>
							{/each}
						{/if}
					</div>
				</section>
			{:else}
				<p class="none" style="margin-top: {52 * k}px">{person.mine ? "You haven't made a project yet." : `${person.name} hasn't made a project yet.`}{#if person.mine} <a href="/projects/new">Start one</a>{/if}</p>
			{/if}
		</div>
	{:else}
		<!-- Narrow: the same, one under another. -->
		<div class="stack-lg column">
			<header class="profile-head">
				{@render picture('')}
				<div class="stack-sm who">
					<h1>{person.name}</h1>
					{@render facts()}
				</div>
			</header>
			<div class="row narrow-box">
				{@render box()}
				<div class="narrow-actions">
					{@render star(person, 'btn ghost small star-narrow', toggleStar)}
					{#if !person.mine}<button type="button" class="btn ghost small" onclick={openReport}>Report</button>{/if}
				</div>
			</div>
			{#if person.collection.length}
				<div class="stamp-row" aria-label="Stamps they've collected">
					{#each person.collection as st (st.id)}<img src={st.type.image_url} alt="{st.type.name} stamp" title={st.type.name} style="rotate: {st.rotation}deg" />{/each}
				</div>
			{/if}
			{#if shown}
				<section class="stack-sm" aria-label="{person.name}'s projects">
					{#key shown.id}
						<div in:fly={motion({ x: dir * 48, duration: 350 })}>{@render card(shown, 'h2')}</div>
					{/key}
					<div class="row pager">
						<button type="button" class="btn ghost small" disabled={!before} onclick={() => show(before)}>Newer</button>
						<span class="small">{at + 1} of {person.projects.length}</span>
						<button type="button" class="btn ghost small" disabled={!after} onclick={() => show(after)}>Older</button>
					</div>
					{#if person.mine}<p class="open"><a class="btn ghost small" href="/projects/{shown.id}">Open {shown.name}</a></p>{/if}
				</section>
				<section class="ships narrow-ships" aria-label="Ships of {shown.name}">
					{#key shown.id}
						<div class="stack ship-list" in:fly={motion({ y: 24, duration: 350, delay: 100 })}>
							{#each shown.ships as s (s.id)}{@render ship(s)}{:else}<p class="none">{shown.name} hasn't shipped yet.</p>{/each}
						</div>
					{/key}
				</section>
			{:else}
				<p class="muted">{person.mine ? "You haven't made a project yet." : `${person.name} hasn't made a project yet.`}{#if person.mine} <a href="/projects/new">Start one</a>{/if}</p>
			{/if}
		</div>
	{/if}

	{#if person.mine}
		<dialog bind:this={editor} class="sheet editor" aria-labelledby="edit-title">
			<form class="stack" onsubmit={saveBox}>
				<h2 id="edit-title">Your box</h2>
				<p class="small">HTML and CSS, up to 20,000 characters. Everyone sees it as it looks below: no scripts, links don't go anywhere, and pictures from other sites don't load: add yours with "Add a picture".</p>
				<div class="edit-grid">
					<textarea bind:this={source} bind:value={draft} spellcheck="false" aria-label="Your box's HTML and CSS" maxlength="20000"></textarea>
					<div class="stack-sm">
						<span class="small muted">Preview</span>
						<div class="box preview" style="background-image: url({paper})"><ProfileBox html={draft} title="Preview of your box" /></div>
						<span class="small muted">{draft.length.toLocaleString()} / 20,000</span>
					</div>
				</div>
				{#if boxError}<p class="callout warn small">{boxError}</p>{/if}
				<div class="row actions">
					<input bind:this={picker} type="file" accept="image/png,image/jpeg,image/gif,image/webp" hidden onchange={(e) => addPicture(e.currentTarget.files?.[0])} />
					<button type="button" class="btn ghost small add-picture" disabled={uploading} onclick={() => picker.click()}>{uploading ? 'Uploading…' : 'Add a picture'}</button>
					<button type="button" class="btn ghost small" onclick={() => (draft = STARTER)}>Start over</button>
					<button type="button" class="btn ghost small" onclick={() => editor.close()}>Cancel</button>
					<button class="btn primary small" disabled={saving}>{saving ? 'Saving…' : 'Save'}</button>
				</div>
			</form>
		</dialog>
	{:else}
		<dialog bind:this={reporter} class="sheet" aria-labelledby="report-title">
			{#if reported}
				<div class="stack">
					<h2 id="report-title">Thanks</h2>
					<p>An admin will take a look at {person.name}'s profile.</p>
					<div class="row actions"><button type="button" class="btn primary small" onclick={() => reporter.close()}>Done</button></div>
				</div>
			{:else}
				<form class="stack" onsubmit={sendReport}>
					<h2 id="report-title">Report {person.name}'s profile</h2>
					<label class="stack-sm">
						<span>What's wrong with it?</span>
						<textarea bind:value={reason} maxlength="1000" required></textarea>
					</label>
					{#if reportError}<p class="callout warn small">{reportError}</p>{/if}
					<div class="row actions">
						<button type="button" class="btn ghost small" onclick={() => reporter.close()}>Cancel</button>
						<button class="btn primary small" disabled={!reason.trim()}>Report</button>
					</div>
				</form>
			{/if}
		</dialog>
	{/if}

	<!-- The list of everyone is only for admins until it's opened up. -->
	<p class="small everyone"><a href="/people/projects">See everyone's projects</a></p>
{/if}

<style>
	.everyone { text-align: center; }
	.none { text-align: center; color: var(--muted); }

	/* ---- Wide: the Figma frame, scaled by --k ---- */
	/* overflow-x: the cars either side run off the edges. */
	.stage { position: relative; display: flex; flex-direction: column; align-items: center; margin-top: calc(4px * var(--k)); overflow-x: clip; }
	/* The Figma's "foreground", as the Home train's (FeaturedTrain.svelte): the
	   1728px frame, centred, stretching sideways on wider windows. Things in
	   it are placed by the frame's x as a share of 1728, and down from the
	   top of the boxcar (frame y 197). */
	.trackside {
		position: absolute;
		top: 0;
		left: 50%;
		width: max(calc(1728px * var(--k)), 100%);
		height: calc(620px * var(--k));
		translate: -50% 0;
		pointer-events: none;
	}
	/* "Rail/Track" at frame y 544: ties 58px apart (the texture's eight to
	   464px, not squeezed as on Home), and the 11px steel rail along their top. */
	.track-run {
		position: absolute;
		inset: calc(347px * var(--k)) 0 auto;
		height: calc(43px * var(--k));
		background: var(--tie) calc(2.5px * var(--k)) 0 / calc(464px * var(--k)) calc(348px * var(--k)) repeat-x;
	}
	.track-run::before {
		content: '';
		position: absolute;
		inset: 0 0 auto;
		height: calc(11px * var(--k));
		background: var(--rail) 0 0 / auto 100% repeat-x;
	}
	/* Gravel banks: the dirt texture under a tint, cut to the Figma's ragged
	   outline, each offset as its Figma fill was. */
	.gravel {
		position: absolute;
		width: calc(2259 / 1728 * 100%);
		height: calc(212px * var(--k));
		mask: var(--mask) 0 0 / 100% 100% no-repeat;
		--tile: calc(512px * var(--k)) calc(512px * var(--k));
	}
	.front-1 {
		left: calc(-223 / 1728 * 100%);
		top: calc(359px * var(--k));
		background: linear-gradient(rgb(131 135 124 / 0.19), rgb(131 135 124 / 0.19)), var(--gravel) calc(133px * var(--k)) calc(-85px * var(--k)) / var(--tile);
	}
	/* Mirrored, and a little taller. */
	.front-2 {
		left: calc(-346 / 1728 * 100%);
		top: calc(363px * var(--k));
		height: calc(236px * var(--k));
		scale: -1 1;
		mask-image: var(--mask-tall);
		background: linear-gradient(rgb(0 0 0 / 0.22), rgb(0 0 0 / 0.22)), var(--gravel) calc(-183px * var(--k)) calc(-78.26px * var(--k)) / var(--tile);
	}
	.front-3 {
		left: calc(-421 / 1728 * 100%);
		top: calc(379px * var(--k));
		background: linear-gradient(rgb(0 0 0 / 0.6), rgb(0 0 0 / 0.6)), var(--gravel) calc(133px * var(--k)) calc(-53px * var(--k)) / var(--tile);
	}

	/* Their car and the ones coupled to it, all moving together, in front of
	   the postcards, which tuck up behind it. */
	.train { position: relative; z-index: 3; flex: none; touch-action: pan-y; cursor: grab; will-change: translate; }
	.train.dragging, .train.dragging .neighbour { cursor: grabbing; }
	.train.dragging, .train.dragging * { user-select: none; -webkit-user-select: none; }
	/* Each thing is drawn at its own size and scaled into its box. */
	.banner, .ship { position: relative; flex: none; }

	/* The neighbouring boxcars: someone else's, a little darker, till you point at one. */
	.neighbour {
		position: absolute;
		top: 0;
		padding: 0;
		border: 0;
		background: none;
		font: inherit;
		cursor: pointer;
		filter: brightness(0.78) saturate(0.85);
		transition: filter 0.2s;
	}
	.neighbour:hover:not(:disabled), .neighbour:focus-visible { filter: none; }
	.neighbour:focus-visible { outline: 3px solid var(--focus, #f5d77a); outline-offset: 4px; }
	.neighbour .design { display: block; }
	/* The couplings at both its ends, at the height of the frame's bottom rail:
	   there's one in every gap, whichever cars it's between. */
	.coupler { position: absolute; top: 296px; width: 28px; height: 12px; border-radius: 2px; background: #2b2321; box-shadow: inset 0 2px 0 rgb(255 255 255 / 0.08); }
	.coupler.before { right: 100%; }
	.coupler.after { left: 100%; }
	/* The next person's car, two along, as theirs is drawn. */
	.banner.incoming { position: absolute; top: 0; }
	.design { position: absolute; top: 0; left: 0; transform-origin: 0 0; }

	.car { position: absolute; inset: 0; width: 100%; height: 100%; pointer-events: none; }
	.picture.on-car { position: absolute; left: 44px; top: 37px; width: 63px; height: 62px; border-radius: 3px; box-shadow: 0 2px 6px rgb(0 0 0 / 0.5); }
	.picture.on-car.initial { font-size: 36px; }
	.name {
		position: absolute;
		left: 118px;
		top: 34px;
		width: 270px;
		height: 62px;
		display: flex;
		align-items: center;
		font-size: 56px;
		line-height: 1;
		overflow: hidden;
		overflow-wrap: anywhere;
	}
	.name.long { font-size: 40px; }
	.name.longer { font-size: 28px; }
	.on-car-facts { position: absolute; left: 44px; top: 101px; width: 240px; }
	.on-car-facts .facts { font-size: 15px; line-height: 22px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
	.on-car-box { position: absolute; left: 44px; top: 128px; }
	/* Beside their numbers, as in the frame (Group 55). */
	.report {
		position: absolute;
		left: 343px;
		top: 104px;
		width: 42px;
		height: 17px;
		padding: 0;
		font-size: 13px;
		line-height: 17px;
		color: #000;
		text-shadow: none;
		background: #af4343;
		border: 0;
		cursor: pointer;
	}
	.report:hover { background: #c04f4f; }
	/* Their stars, the same size beside it, in gold: filled once you've given one. */
	.star {
		position: absolute;
		left: 291px;
		top: 104px;
		min-width: 46px;
		height: 17px;
		padding: 0 5px;
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 3px;
		font-size: 13px;
		line-height: 17px;
		color: #000;
		text-shadow: none;
		background: #b8995a;
		border: 0;
		white-space: nowrap;
	}
	button.star { cursor: pointer; }
	button.star:hover { background: #cbab68; }
	.star.on { background: #e9c25a; }
	button.star.on:hover { background: #f2cf6c; }
	.star:focus-visible { outline: 2px solid var(--text); outline-offset: 2px; }
	/* Theirs alone, where Report would be. */
	.star.mine { left: 339px; }
	.report:focus-visible { outline: 2px solid var(--text); outline-offset: 2px; }
	.cork { position: absolute; left: 641px; top: 36px; width: 333px; height: 244px; background-size: 100% 100%; }
	/* The inner panel of the board (its top-left at 10, 11; 313 x 222): a stamp's
	   corner over its edge is hidden, as if under the frame. */
	.cork-stamps { position: absolute; inset: 0; clip-path: inset(11px 10px 11px 10px round 2px); }
	.pinned { position: absolute; height: var(--stamp); width: auto; max-width: calc(var(--stamp) * 1.3); translate: -50% -50%; filter: drop-shadow(0 3px 4px rgb(0 0 0 / 0.55)); }
	/* Their own: a button holding the stamp, picked up while it's dragged. */
	.pinned.movable { padding: 0; border: 0; background: none; cursor: grab; touch-action: none; transition: scale 0.12s, filter 0.12s; }
	.pinned.movable img { display: block; height: var(--stamp); width: auto; max-width: calc(var(--stamp) * 1.3); pointer-events: none; }
	.pinned.movable:hover { scale: 1.04; }
	.pinned.held { z-index: 2; cursor: grabbing; scale: 1.08; filter: drop-shadow(0 10px 10px rgb(0 0 0 / 0.55)); }
	.pinned.movable:focus-visible { outline: 2px solid var(--text); outline-offset: 3px; }
	.cork-error { position: absolute; left: 10px; right: 10px; bottom: 8px; font-size: 14px; color: #ffd9cf; }

	/* The carousel: every postcard near the middle is drawn at full size and
	   moved and scaled into its place, so picking another slides them along.
	   Ones two along wait, out of sight, to slide in. */
	/* Its top edge is cut just under the boxcar's roof (the car and the gap
	   under it are 401px; the roof's top row of pixels is see-through, so 4px
	   lower), so postcards slid up behind the car don't show over it. */
	.carousel {
		position: relative;
		z-index: 2;
		align-self: stretch;
		overflow-x: clip;
		clip-path: inset(calc(-397px * var(--k)) -100px -100px -100px);
	}
	/* All the postcards, together, moving with the train: tucked up behind
	   their car, they go a beat after the ships do, gathering speed; they
	   come down settling. */
	.ride { position: absolute; inset: 0; }
	.deck { position: absolute; inset: 0; transition: translate 0.42s cubic-bezier(0.2, 0.8, 0.3, 1); }
	.deck.tucked { translate: 0 calc(-560px * var(--k)); transition: translate 0.32s cubic-bezier(0.5, 0, 0.9, 0.4) 0.12s; }
	/* With others to slide in behind it first. */
	.deck.tucked.late { transition-delay: 0.3s; }
	.deck.still { transition: none; }
	.open.tucked { opacity: 0; pointer-events: none; }
	.slot {
		position: absolute;
		top: 0;
		left: 50%;
		transform-origin: 0 0;
		filter: brightness(0.92);
		transition: transform 0.38s cubic-bezier(0.22, 0.8, 0.25, 1), opacity 0.3s, filter 0.25s;
	}
	.slot.middle, .slot:hover { filter: none; }
	.slot.middle { z-index: 2; }
	.slot.gone { opacity: 0; pointer-events: none; }
	@media (prefers-reduced-motion: reduce) { .slot { transition: none; } }
	.show { position: absolute; inset: 0; z-index: 3; padding: 0; border: 0; border-radius: 6px; background: none; cursor: pointer; }
	.show:focus-visible { outline: 3px solid var(--text); outline-offset: 4px; }
	.open { position: relative; z-index: 2; display: flex; justify-content: center; margin: 12px 0 0; transition: opacity 0.2s; }
	.open .btn.ghost { box-shadow: inset 0 0 0 2px var(--head); }
	.ships, .ship-list { display: flex; flex-direction: column; align-items: center; }
	.ships { position: relative; z-index: 1; }
	/* Holds its place while the ships are up, so the page doesn't jump. */
	.ship-list { min-height: calc(211.46px * var(--k)); }
	/* Every ship the same size here, as in the frame. */
	.ship :global(.postcard) { width: 780px; height: 424px; min-height: 0; }

	.facts { margin: 0; }

	/* ---- Their box ---- */
	.box { position: relative; width: 345px; height: 149px; background-size: 100% 100%; border-radius: 4px; }
	.box-empty { margin: 0; padding: 8px; font-size: 15px; line-height: 1.4; color: #5c524c; text-shadow: none; }
	.box-edit {
		position: absolute;
		right: 6px;
		bottom: 6px;
		padding: 2px 10px;
		font-size: 13px;
		color: #efe9dc;
		text-shadow: none;
		background: rgb(43 37 34 / 0.85);
		border: 0;
		border-radius: 3px;
		cursor: pointer;
	}
	.box-edit:hover { background: #2b2522; }
	.sheet {
		width: min(560px, calc(100vw - 32px));
		padding: 24px 28px;
		color: var(--text);
		background: var(--row-bg);
		border: 0;
		border-radius: var(--radius);
		box-shadow: 0 24px 60px rgb(0 0 0 / 0.6);
		text-shadow: none;
	}
	.sheet.editor { width: min(900px, calc(100vw - 32px)); }
	.sheet::backdrop { background: rgb(0 0 0 / 0.7); }
	.sheet h2 { font-size: 30px; }
	.sheet textarea { min-height: 120px; }
	.sheet .actions { justify-content: flex-end; }
	.sheet .add-picture { margin-right: auto; }
	.sheet .btn.ghost { box-shadow: inset 0 0 0 2px var(--head); }
	.edit-grid { display: grid; grid-template-columns: minmax(0, 1fr) 345px; gap: 20px; align-items: start; }
	.edit-grid textarea { min-height: 300px; font: 14px/1.5 ui-monospace, monospace; tab-size: 2; }
	@media (max-width: 760px) { .edit-grid { grid-template-columns: 1fr; } }

	/* ---- Narrow ---- */
	.profile-head { display: flex; align-items: center; gap: 24px; }
	.picture:not(.on-car) { flex: none; width: 112px; height: 112px; border-radius: 50%; object-fit: cover; box-shadow: 0 6px 18px rgb(0 0 0 / 0.45); }
	.picture.initial { display: grid; place-items: center; font-size: 56px; background: var(--navy-deep); color: var(--text); }
	.who { min-width: 0; }
	.who h1 { font-size: clamp(40px, 5vw, 64px); line-height: 1; overflow-wrap: anywhere; }
	.who .facts { font-size: 20px; line-height: 1.5; }
	.stamp-row { display: flex; flex-wrap: wrap; gap: 12px; }
	.stamp-row img { height: 64px; width: auto; filter: drop-shadow(0 3px 4px rgb(0 0 0 / 0.5)); }
	.pager { justify-content: space-between; align-items: center; }
	.pager .btn.ghost { box-shadow: inset 0 0 0 2px var(--head); }
	.narrow-box { align-items: flex-end; gap: 12px; }
	.narrow-actions { display: flex; flex-direction: column; gap: 8px; align-items: stretch; }
	.star-narrow.on { color: #f2cf6c; }
	.star-narrow.mine { cursor: default; text-align: center; }

	.ghost-head { height: 112px; border-radius: var(--radius); background: rgb(240 232 215 / 0.14); }
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
	@media (max-width: 640px) {
		.profile-head { gap: 16px; }
		.picture:not(.on-car) { width: 76px; height: 76px; }
		.picture.initial { font-size: 40px; }
	}
</style>
