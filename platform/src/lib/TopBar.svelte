<script>
	// The nav from the Figma "home" frame: a baked film strip (node 110:371) with the
	// Hack Club crossing sign and name in its left window, links in the middle window, and the
	// signed-in person in the right one.
	import { page } from '$app/state';
	import film from './assets/film-nav.webp';
	// The yellow "H C" railroad-crossing sign. The Figma's white crossbuck
	// ("Group 5" on the assets page), also tried, is in ./assets/crossbuck.svg.
	import logo from './assets/crossing-hc.webp';
	import { api, signOut } from './api.js';
	import StampIcon from './StampIcon.svelte';
	import { session, refresh, isReviewer, isAdmin } from './session.svelte.js';

	const links = [
		['/home', 'Home'],
		['/shop', 'Shop'],
		['/boxes', 'Boxes'],
		['/guides', 'Docs']
	];
	// Just the first name, without the "(dev)" test users carry.
	const firstName = $derived(session.me ? session.me.name.replace(/\s*\(dev\)$/, '').trim().split(/\s+/)[0] : '');
	// A name they chose shows in full; otherwise the first of their Hack Club name.
	const shownName = $derived(session.me?.name_customized ? session.me.name : firstName);

	// Clicking the name changes it (PATCH /me). Their legal name, on their Hack
	// Club account, stays as it is for prizes and grants.
	let nameDialog;
	let nameDraft = $state('');
	let nameError = $state('');
	let savingName = $state(false);
	function editName() {
		nameDraft = session.me.name;
		nameError = '';
		nameDialog.showModal();
	}
	async function saveName(name) {
		nameError = '';
		savingName = true;
		try {
			await api('PATCH', '/me', { name });
			await refresh();
			nameDialog.close();
		} catch (e) {
			nameError = e.message;
		} finally {
			savingName = false;
		}
	}
	// The logo spins once around for each click, on top of going Home.
	let turns = $state(0);

	const active = (href) => page.url.pathname === href || page.url.pathname.startsWith(href + '/');

	// Their own pages (profile, orders, settings, and admin/review for staff)
	// sit in a dropdown under their name instead of a row of tiny links.
	let menuOpen = $state(false);
	let menuEl = $state();
	let menuBtn = $state();
	function closeMenu(focusButton = false) {
		menuOpen = false;
		if (focusButton) menuBtn?.focus();
	}
	// Closed again after going anywhere.
	$effect(() => {
		page.url.pathname;
		menuOpen = false;
	});
	$effect(() => {
		if (!menuOpen) return;
		const onDown = (e) => {
			if (!menuEl?.contains(e.target)) closeMenu();
		};
		const onKey = (e) => {
			if (e.key === 'Escape') closeMenu(true);
		};
		document.addEventListener('pointerdown', onDown);
		document.addEventListener('keydown', onKey);
		return () => {
			document.removeEventListener('pointerdown', onDown);
			document.removeEventListener('keydown', onKey);
		};
	});
</script>

<header class="topbar" data-press style="background-image: url({film})">
	<div class="window w-left">
		<!-- The logo and the name both go to Home when signed in, else the landing page. -->
		<a class="brand-logo" href={session.me ? '/home' : '/'} onclick={() => turns++}><img src={logo} alt="Crossroads home" width="60" height="60" style:rotate="{turns * 360}deg" /></a>
		<a class="brand" href={session.me ? '/home' : '/'}>Crossroads</a>
	</div>
	<nav class="window w-mid" aria-label="Main">
		{#each links as [href, label]}
			<a class="nav" class:active={active(href)} aria-current={active(href) ? 'page' : undefined} {href}>{label}</a>
		{/each}
	</nav>
	{#if session.me}
		<div class="window w-right">
			<div class="who">
				<span class="wholine"><button class="name-btn" onclick={editName} title="Change your name" aria-haspopup="dialog">{shownName}</button> · {session.me.stamps}<StampIcon label="tickets" /></span>
				<div class="menu" bind:this={menuEl}>
					<button class="menu-btn" bind:this={menuBtn} aria-haspopup="true" aria-expanded={menuOpen} aria-controls="account-menu" onclick={() => (menuOpen = !menuOpen)}>
						Menu <span class="caret" aria-hidden="true">▾</span>
					</button>
					{#if menuOpen}
						<div class="menu-list" id="account-menu">
							<a href="/people/{session.me.id}">Profile</a>
							<a href="/people">People/Projects</a>
							<a href="/shop/orders">Orders</a>
							{#if session.me.emporium}<a href="/emporium" title="The Smugglers' Emporium">Emporium</a>{/if}
							{#if isReviewer()}<a href="/review">Review</a>{/if}
							{#if isAdmin()}<a href="/admin">Admin</a>{/if}
							<a href="/settings">Settings</a>
							<hr />
							<button onclick={signOut}>Sign out</button>
						</div>
					{/if}
				</div>
			</div>
		</div>
	{/if}
</header>

<dialog class="name-dialog" bind:this={nameDialog} aria-labelledby="name-title">
	<form class="stack" onsubmit={(e) => { e.preventDefault(); saveName(nameDraft); }}>
		<h2 id="name-title">Your name</h2>
		<label class="field">
			<span>What people see on Crossroads</span>
			<!-- svelte-ignore a11y_autofocus -->
			<input bind:value={nameDraft} maxlength="50" required autocomplete="nickname" autofocus />
		</label>
		<p class="small muted">Your legal name stays on your Hack Club account, for prizes and grants.</p>
		{#if nameError}<p class="callout warn small" role="alert">{nameError}</p>{/if}
		<div class="row actions">
			{#if session.me?.name_customized}
				<button type="button" class="link-btn small" disabled={savingName} onclick={() => saveName(null)}>Use my Hack Club name</button>
			{/if}
			<span class="spacer"></span>
			<button type="button" class="btn ghost" onclick={() => nameDialog.close()}>Cancel</button>
			<button class="btn primary" disabled={savingName || !nameDraft.trim()}>{savingName ? 'Saving…' : 'Save'}</button>
		</div>
	</form>
</dialog>

<style>
	/* A click's spin eases in, goes about 8 degrees past, then settles back.
	   Pointing at it tips it back a little; that's transform, not rotate, so
	   the two can run at once. */
	.brand-logo img { transition: rotate 0.6s cubic-bezier(0.3, 0, 0.25, 1.2), transform 0.25s ease-out; }
	@media (hover: hover) {
		.brand-logo:hover img { transform: rotate(-12deg); }
	}
	@media (prefers-reduced-motion: reduce) {
		.brand-logo img { transition: none; }
		.brand-logo:hover img { transform: none; }
	}
	/* The name reads as the name, not a link, until you point at it. */
	.topbar .who .name-btn {
		padding: 0;
		font: inherit;
		color: var(--text);
		background: none;
		border: 0;
		cursor: pointer;
		max-width: 12em;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		vertical-align: bottom;
		text-decoration: underline transparent;
		text-underline-offset: 3px;
		transition: text-decoration-color 0.15s;
	}
	.topbar .who .name-btn:hover { text-decoration-color: currentColor; }
	.wholine { display: inline-flex; align-items: baseline; gap: 0.3em; }
	/* Their own pages, in a dropdown under their name. */
	.menu { position: relative; }
	.topbar .who .menu-btn {
		display: inline-flex;
		align-items: baseline;
		gap: 0.3em;
		padding: 2px 0;
		font: inherit;
		font-size: 0.85em;
		background: none;
		border: 0;
		cursor: pointer;
		text-decoration: underline transparent;
		text-underline-offset: 3px;
		transition: text-decoration-color 0.15s, color 0.15s;
	}
	.topbar .who .menu-btn:hover,
	.topbar .who .menu-btn[aria-expanded='true'] { color: var(--text); text-decoration-color: currentColor; }
	.caret { font-size: 0.8em; transition: rotate 0.15s; }
	.menu-btn[aria-expanded='true'] .caret { rotate: 180deg; }
	.menu-list {
		position: absolute;
		top: calc(100% + 8px);
		right: 0;
		z-index: 50;
		display: flex;
		flex-direction: column;
		min-width: 200px;
		padding: 8px;
		background: var(--row-bg);
		border-radius: 14px;
		box-shadow: 0 16px 40px rgb(0 0 0 / 0.6);
		font-size: 20px;
		line-height: 1.2;
	}
	.topbar .who .menu-list > a,
	.topbar .who .menu-list > button {
		display: block;
		padding: 8px 14px;
		font: inherit;
		color: var(--text);
		text-align: left;
		text-decoration: none;
		white-space: nowrap;
		background: none;
		border: 0;
		border-radius: 8px;
		cursor: pointer;
	}
	.menu-list > a:hover, .menu-list > button:hover,
	.menu-list > a:focus-visible, .menu-list > button:focus-visible { background: rgb(255 255 255 / 0.12); }
	.menu-list hr { margin: 6px 8px; border-top-color: rgb(255 255 255 / 0.15); }
	.name-dialog {
		width: min(480px, calc(100vw - 32px));
		padding: 24px 28px;
		color: var(--text);
		background: var(--row-bg);
		border: 0;
		border-radius: var(--radius);
		box-shadow: 0 24px 60px rgb(0 0 0 / 0.6);
		font-family: 'Crimson Pro', Georgia, serif;
	}
	.name-dialog::backdrop { background: rgb(0 0 0 / 0.7); }
	.name-dialog h2 { font-size: 36px; }
	.name-dialog p { margin: 0; }
	.name-dialog .btn.ghost { box-shadow: inset 0 0 0 2px var(--head); }
	.actions { align-items: center; }
	.spacer { flex: 1; }
</style>
