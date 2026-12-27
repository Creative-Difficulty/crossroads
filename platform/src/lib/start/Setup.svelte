<script>
	// What's left once someone has their ticket. The backend says which steps
	// are done (GET /onboarding), from how things really are. One is open at a
	// time; ?step= opens a particular one.
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { api, get, peek, signIn } from '#lib/api.js';
	import { event } from '#lib/analytics.js';
	import { hours, PROJECT_CATEGORIES, linkFixesMode, linkLocksType, modeLock } from '#lib/format.js';
	import JournalModePicker from '#lib/JournalModePicker.svelte';
	import { session, refresh } from '#lib/session.svelte.js';
	import { kindOf } from './answers.js';

	// state: GET /onboarding's answer. reload: asks for it again.
	let { state: at, reload } = $props();

	const TITLES = {
		slack: 'Get on Slack',
		hackatime: 'Track your hours',
		project: 'Start a project',
		link: 'Link your project',
		profile: 'Take your seat'
	};
	const step = $derived(Object.fromEntries(at.steps.map((s) => [s.id, s])));
	const later = $state({}); // put off, this visit
	const allDone = $derived(at.steps.every((s) => s.done));
	const requiredDone = $derived(at.steps.every((s) => s.done || !s.required));

	const upNext = () => at.steps.find((s) => !s.done && !later[s.id])?.id ?? null;
	const asked = page.url.searchParams.get('step');
	let open = $state(untrack(() => (asked in TITLES ? asked : upNext())));
	// A step that gets done hands over to the next one.
	let wasDone = untrack(() => at.steps.filter((s) => s.done).map((s) => s.id));
	$effect(() => {
		const done = at.steps.filter((s) => s.done).map((s) => s.id);
		untrack(() => {
			const fresh = done.filter((id) => !wasDone.includes(id));
			for (const id of fresh) event('Setup Step Done', { step: id });
			if (fresh.includes(open)) open = upNext();
			wasDone = done;
		});
	});
	function putOff(id) {
		later[id] = true;
		open = upNext();
	}

	let busy = $state('');
	let error = $state('');
	async function run(what, fn) {
		error = '';
		busy = what;
		try {
			await fn();
		} catch (e) {
			error = e.message;
		} finally {
			busy = '';
		}
	}

	// ---- Hackatime: look again every few seconds while they're setting it
	// up, and as soon as they come back to this tab.
	// The backend reuses Hackatime's answer for 30 seconds, so the timer is
	// cheap; "Check now" and coming back to this tab (from Hackatime) ask anew.
	const checkHackatime = () => run('hackatime', () => reload(true));
	$effect(() => {
		if (open !== 'hackatime' || step.hackatime.done) return;
		const visible = () => document.visibilityState === 'visible';
		const timer = setInterval(() => visible() && reload().catch(() => {}), 10_000);
		const back = () => visible() && reload(true).catch(() => {});
		document.addEventListener('visibilitychange', back);
		return () => {
			clearInterval(timer);
			document.removeEventListener('visibilitychange', back);
		};
	});
	const HACKATIME = 'https://hackatime.hackclub.com';
	let opened = $state(false); // they've gone to Hackatime this visit
	const connectHackatime = () => {
		opened = true;
		event('Hackatime Connect Clicked');
		window.open(HACKATIME, '_blank', 'noopener');
	};
	const isPrivate = (problem) => /private/i.test(problem ?? '');

	// ---- Their project, and which Hackatime time counts toward it.
	let projects = $state(peek('/projects') ?? null);
	let tracked = $state(null);
	const mine = $derived(projects?.find((p) => p.id === at.ticket?.project_id) ?? projects?.[0] ?? null);
	let linked = $state([]);
	async function loadLink() {
		projects = await get('/projects');
		if (step.hackatime.done) tracked = await get('/hackatime/projects');
	}
	// Only when one of the two changes, not on every poll of GET /onboarding.
	const linkInputs = $derived(`${step.project.done}|${step.hackatime.done}`);
	$effect(() => {
		linkInputs;
		untrack(() => loadLink().catch((e) => (error = e.message)));
	});

	let name = $state('');
	let category = $state('');
	let journal_mode = $state(''); // how a hardware project tracks its time
	const makeProject = (e) => {
		e.preventDefault();
		run('project', async () => {
			await api('POST', '/projects', { name, ...kindOf(category, journal_mode) });
			event('Project Created', { kind: category || 'none' });
			await reload();
		});
	};
	const link = (e) => {
		e.preventDefault();
		// The first one linked commits the project, so ask, as the project form does.
		const ask = [mine.hardware && linkFixesMode, linkLocksType(mine.hardware)].filter(Boolean).join(' ');
		const links = !mine.hardware || mine.journal_mode === 'hackatime'; // any other can't, and the backend says why
		if (links && !mine.hackatime_projects.length && !confirm(`${ask} Go ahead?`)) return;
		run('link', async () => {
			await api('PATCH', `/projects/${mine.id}`, { hackatime_projects: [...new Set([...mine.hackatime_projects, ...linked])] });
			await reload();
		});
	};

	// ---- Their name, and being seen.
	const publicName = (me) => (me.name_customized ? me.name : me.name.replace(/\s*\(dev\)$/, '').trim().split(/\s+/)[0]);
	const shown = untrack(() => publicName(session.me));
	let seatName = $state(shown);
	let onTrain = $state(untrack(() => session.me.on_landing_page === true));
	const takeSeat = (e) => {
		e.preventDefault();
		run('profile', async () => {
			const changes = { on_landing_page: onTrain };
			if (seatName.trim() !== shown) changes.name = seatName;
			await api('PATCH', '/me', changes);
			await api('POST', '/me/profile-public');
			event('Profile Made Public');
			await refresh();
			await reload();
		});
	};

	// Home keeps the list until it's finished.
	const leave = () =>
		run('leave', async () => {
			if (allDone) {
				await api('POST', '/onboarding/finish');
				event('Setup Finished');
				await refresh();
			}
			await goto(allDone && mine ? `/projects/${mine.id}` : '/home');
		});
</script>

<div class="setup">
	<h1>{allDone ? "You're all set!" : `All aboard, ${shown}!`}</h1>
	<p class="lead">
		{#if allDone}
			Every step is punched. Build something, then ship it when it works.
		{:else if requiredDone}
			You're ready to build. The rest can wait, but it's quick.
		{:else}
			Here's what to set up. Only the first two are needed before you build.
		{/if}
	</p>
	{#if error}<p class="callout warn" role="alert">{error}</p>{/if}

	<ol class="steps">
		{#each at.steps as s (s.id)}
			<li class:done={s.done} class:open={open === s.id}>
				<h2>
					<button class="step-head" aria-expanded={open === s.id} aria-controls="step-{s.id}" onclick={() => (open = open === s.id ? null : s.id)}>
						<span class="step-title">{TITLES[s.id]}</span>
						<span class="status">{s.done ? 'Punched' : s.required ? 'Needed' : later[s.id] ? 'Later' : 'Optional'}</span>
					</button>
				</h2>
				{#if open === s.id}
					<div class="step-body" id="step-{s.id}">
						{#if s.id === 'slack'}
							{#if s.done}
								<p>You're connected. Say hi in <a href="https://hackclub.enterprise.slack.com/archives/C0CDHHFABAR" target="_blank" rel="noreferrer">#crossroads</a>, and ask anything in <a href="https://hackclub.enterprise.slack.com/archives/C0CD7F4RBK9" target="_blank" rel="noreferrer">#crossroads-help</a>.</p>
							{:else}
								<p>Everyone on Crossroads talks on the Hack Club Slack. It's also how we find your coding time.</p>
								<ol class="how">
									<li><a href="https://hackclub.com/slack" target="_blank" rel="noreferrer">Join the Hack Club Slack</a>.</li>
									<li>Link it to your account on <a href="https://auth.hackclub.com" target="_blank" rel="noreferrer">Hack Club Auth</a>.</li>
									<li>Sign in again here, so we can see it.</li>
								</ol>
								<div class="row"><button class="btn go" onclick={() => signIn('/start')}>I've linked it</button></div>
							{/if}
						{:else if s.id === 'hackatime'}
							{#if s.done}
								<p>We can read your Hackatime. Time since August 1 counts, on projects you link here.</p>
							{:else}
								<p>Hackatime counts the time you spend coding. Only counted hours can be approved, so connect it before you start.</p>
								{#if !step.slack.done}
									<p class="waiting" role="status"><span class="lamp" aria-hidden="true"></span>Get on Slack first. Hackatime finds you through it.</p>
								{:else if isPrivate(s.problem)}
									<p class="waiting" role="status"><span class="lamp" aria-hidden="true"></span>{s.problem}</p>
									<div class="row">
										<a class="btn go" href="{HACKATIME}/my/settings" target="_blank" rel="noreferrer">Open Hackatime settings</a>
										<button class="btn ghost" disabled={busy === 'hackatime'} onclick={checkHackatime}>{busy === 'hackatime' ? 'Checking…' : 'Check now'}</button>
									</div>
								{:else}
									<ol class="connect">
										<li class:now={!opened}>
											<span class="num" aria-hidden="true">1</span>
											<div>
												<b>Connect Hackatime</b>
												<span>Sign in there with the same Slack account. It's free.</span>
												<button class="btn go" onclick={connectHackatime}>Connect Hackatime ↗</button>
											</div>
										</li>
										<li class:now={opened}>
											<span class="num" aria-hidden="true">2</span>
											<div>
												<b>Add it to your editor</b>
												<span>Hackatime walks you through it for VS Code, JetBrains, Vim and more.</span>
												<a href="{HACKATIME}/my/wakatime_setup" target="_blank" rel="noreferrer">Open the editor setup ↗</a>
											</div>
										</li>
										<li>
											<span class="num" aria-hidden="true">3</span>
											<div>
												<b>Come back here</b>
												<span>We look every few seconds and punch this step the moment we find you.</span>
											</div>
										</li>
									</ol>
									<p class="waiting" role="status"><span class="lamp" aria-hidden="true"></span>{opened ? 'Looking for your Hackatime…' : s.problem}</p>
									<div class="row">
										<button class="btn ghost" disabled={busy === 'hackatime'} onclick={checkHackatime}>{busy === 'hackatime' ? 'Checking…' : 'Check now'}</button>
									</div>
								{/if}
							{/if}
						{:else if s.id === 'project'}
							{#if s.done}
								<p>{#if mine}<a href="/projects/{mine.id}">{mine.name}</a> is on the books.{:else}Your project is on the books.{/if} Add its links and a screenshot when you're ready to ship.</p>
							{:else}
								<p>Pick something small that you'd use yourself. You can change everything about it later.</p>
								<form class="stack" onsubmit={makeProject}>
									<label class="field"><span>Name</span><input bind:value={name} maxlength="100" required placeholder="My cool project" autocomplete="off" /></label>
									<label class="field">
										<span>What is it?</span>
										<select bind:value={category}>
											<option value="">Not sure yet</option>
											{#each Object.entries(PROJECT_CATEGORIES) as [key, label]}<option value={key}>{label}</option>{/each}
											<option value="hardware">Hardware</option>
										</select>
									</label>
									{#if category === 'hardware'}
										<p>How will you track your time?{#if journal_mode}{' '}{modeLock(journal_mode)}{/if}</p>
										<JournalModePicker bind:mode={journal_mode} />
									{/if}
									<div class="row">
										<button class="btn go" disabled={busy === 'project' || !name.trim() || (category === 'hardware' && !journal_mode)}>{busy === 'project' ? 'Starting…' : 'Start it'}</button>
										<button type="button" class="link-btn" onclick={() => putOff(s.id)}>Later</button>
									</div>
								</form>
							{/if}
						{:else if s.id === 'link'}
							{#if s.done}
								<p>Your Hackatime time counts toward {mine?.name ?? 'your project'}. Add more on its edit page.</p>
							{:else if !step.hackatime.done || !step.project.done}
								<p>This one needs {!step.hackatime.done && !step.project.done ? 'Hackatime and a project' : !step.hackatime.done ? 'Hackatime' : 'a project'} first.</p>
								<div class="row"><button class="link-btn" onclick={() => putOff(s.id)}>Later</button></div>
							{:else if tracked?.length}
								<p>Hackatime names a project after its folder. Tick the ones that are {mine?.name ?? 'this project'}.</p>
								<form class="stack" onsubmit={link}>
									<ul class="tracked">
										{#each tracked as t}
											<li><label class="check"><input type="checkbox" value={t.name} bind:group={linked} /><span>{t.name}</span><b>{hours(t.seconds)}</b></label></li>
										{/each}
									</ul>
									<div class="row">
										<button class="btn go" disabled={busy === 'link' || !linked.length || !mine}>{busy === 'link' ? 'Saving…' : 'Count these'}</button>
										<button type="button" class="link-btn" onclick={() => putOff(s.id)}>Later</button>
									</div>
								</form>
							{:else if tracked}
								<p>No coding time yet. Open {mine?.name ?? 'your project'} in your editor and code for a few minutes, then check again.</p>
								<div class="row">
									<button class="btn go" disabled={busy === 'link'} onclick={() => run('link', loadLink)}>{busy === 'link' ? 'Checking…' : 'Check again'}</button>
									<button class="link-btn" onclick={() => putOff(s.id)}>Later</button>
								</div>
							{:else}
								<p role="status">Loading your Hackatime…</p>
							{/if}
						{:else if s.done}
							<p>Your <a href="/people/{session.me.id}">profile</a> is public. Your name and picture settings are in <a href="/settings">Settings</a> and the top bar.</p>
						{:else}
							<p>Others on Crossroads can see your name, projects and stamps once your profile is public. Nobody can until you say so here.</p>
							<form class="stack" onsubmit={takeSeat}>
								<label class="field"><span>Name people see</span><input bind:value={seatName} maxlength="50" required autocomplete="nickname" /></label>
								<label class="check wide">
									<input type="checkbox" bind:checked={onTrain} />
									<span>Put my Slack picture on the homepage trains once a project is approved</span>
								</label>
								<div class="row">
									<button class="btn go" disabled={busy === 'profile' || !seatName.trim()}>{busy === 'profile' ? 'Saving…' : 'Make my profile public'}</button>
									<button type="button" class="link-btn" onclick={() => putOff(s.id)}>Later</button>
								</div>
							</form>
						{/if}
					</div>
				{/if}
			</li>
		{/each}
	</ol>

	<div class="row leave">
		<button class="btn" class:go={requiredDone && !open} class:ghost={!requiredDone || open} disabled={busy === 'leave'} onclick={leave}>
			{allDone ? 'Start building' : 'Go to Home'}
		</button>
		{#if !allDone}<span class="note">What's left will be waiting on Home.</span>{/if}
	</div>
</div>

<style>
	.setup { display: flex; flex-direction: column; gap: 20px; }
	h1 { font-size: clamp(46px, 4.4vw, 72px); text-wrap: balance; overflow-wrap: anywhere; }
	.lead { font-size: 26px; max-width: 52ch; }
	.steps { display: grid; gap: 8px; padding: 0; list-style: none; }
	.steps > li { background: var(--car-bg); border-radius: 16px; overflow: clip; }
	.step-head {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: 16px;
		width: 100%;
		padding: 13px 22px;
		font: inherit;
		font-size: 32px;
		line-height: 1.15;
		text-align: left;
		color: var(--text);
		background: none;
		border: 0;
		border-radius: 16px;
		cursor: pointer;
	}
	.step-head:hover { background: rgb(255 255 255 / 0.07); }
	.step-head:focus-visible { outline-offset: -3px; box-shadow: none; }
	.steps h2 { font-size: inherit; }
	.status { flex: none; font-size: 23px; color: var(--muted); }
	.done .status { color: var(--good); }
	.step-body { display: flex; flex-direction: column; gap: 16px; padding: 2px 22px 22px; font-size: 25px; }
	.how { display: grid; gap: 6px; padding-left: 26px; }
	.waiting { display: flex; align-items: baseline; gap: 12px; padding: 12px 18px; font-size: 23px; background: var(--navy-deep); border-radius: 12px; }
	/* A signal lamp, waiting for the line to clear. */
	.lamp { flex: none; width: 13px; height: 13px; border-radius: 50%; background: var(--warn); animation: blink 1.6s ease-in-out infinite; }
	@keyframes blink { 50% { opacity: 0.25; } }
	.tracked { display: grid; gap: 8px; padding: 0; list-style: none; }
	.tracked .check { padding: 10px 16px; background: var(--navy); border-radius: 10px; }
	.tracked span { flex: 1; min-width: 0; overflow-wrap: anywhere; }
	.wide { align-items: flex-start; font-size: 24px; }
	.wide input { margin-top: 5px; }
	.row { gap: 12px 20px; }
	.row .link-btn { align-self: center; padding: 6px 4px; font-size: 24px; }
	.leave { margin-top: 4px; }
	.note { font-size: 23px; color: var(--muted); }
	/* Connecting Hackatime: three numbered stops, the one to do now lit. */
	.connect { display: grid; gap: 10px; padding: 0; list-style: none; }
	.connect li { display: flex; gap: 16px; align-items: flex-start; padding: 14px 18px; border-radius: 12px; background: rgb(0 0 0 / 0.22); }
	.connect li.now { box-shadow: inset 0 0 0 2px var(--new); }
	.connect li > div { display: flex; flex-direction: column; align-items: flex-start; gap: 6px; }
	.connect li span:not(.num) { font-size: 23px; color: var(--muted); }
	.connect .num { flex: none; display: grid; place-items: center; width: 36px; height: 36px; border-radius: 50%; font-size: 22px; color: #211a08; background: var(--new); }
	.connect .btn { margin-top: 4px; }
	@media (max-width: 560px) {
		.step-head { padding-inline: 16px; font-size: 28px; }
		.step-body { padding-inline: 16px; }
	}
	@media (prefers-reduced-motion: reduce) {
		.lamp { animation: none; }
	}
</style>
