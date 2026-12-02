// How reviewers and admins use the platform (POST /api/review/usage; see
// backend/api/usage.go). Only staff pages call this; participants are never
// tracked. Events are short slugs, never anything anyone typed.
//
// track(kind, target) records one event. use:usage on a page's root does the
// rest from data-track names in its markup:
//
//   - link:   a click on an <a data-track="demo">, or any other link,
//             named by where it goes (github, hackatime, …)
//   - panel:  a <details data-track="…"> opened, or a [data-track-tab] tab
//   - edit:   a change to a field with data-track (once per field per page)
//   - action: a click on a <button data-track="…">
//   - view:   time a [data-track-view="…"] part spends on screen (half of
//             it, or half the window's worth), one event per part when the
//             page closes or is hidden
//
// Events are batched and sent every few seconds, and when the page is hidden.

const ENDPOINT = '/api/review/usage';
const MAX = 100;
let queue = [];
let timer = null;

function flush() {
	clearTimeout(timer);
	timer = null;
	while (queue.length) {
		const events = queue.splice(0, MAX);
		// keepalive, so it still goes when the page is closing. Not api(): it
		// would empty the GET cache for nothing.
		fetch(ENDPOINT, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			body: JSON.stringify({ events }),
			keepalive: true
		}).catch(() => {});
	}
}

if (typeof document !== 'undefined') {
	document.addEventListener('visibilitychange', () => document.visibilityState === 'hidden' && flush());
	addEventListener('pagehide', flush);
}

const slug = (s) =>
	String(s ?? '')
		.toLowerCase()
		.replace(/[^a-z0-9_.:-]+/g, '-')
		.replace(/^-+|-+$/g, '')
		.slice(0, 80);

/**
 * Record one event.
 * @param {'page'|'link'|'panel'|'view'|'edit'|'action'} kind
 * @param {string} target
 * @param {{page?: string, submission?: number|null, ms?: number}} [opts]
 */
export function track(kind, target, opts = {}) {
	const t = slug(target);
	if (!t) return;
	queue.push({
		kind,
		target: t,
		page: String(opts.page ?? '').toLowerCase().replace(/[^a-z0-9_.:/-]+/g, '-').slice(0, 100),
		submission_id: opts.submission ?? null,
		ms: opts.ms == null ? null : Math.min(Math.round(opts.ms), 86_400_000)
	});
	if (queue.length >= MAX) flush();
	else timer ??= setTimeout(flush, 5000);
}

// Where a link goes, for links without a data-track name.
function linkName(a) {
	let url;
	try {
		url = new URL(a.href, location.href);
	} catch {
		return 'link';
	}
	if (url.origin === location.origin) return 'internal:' + (url.pathname.split('/')[1] || 'home');
	const host = url.hostname.replace(/^www\./, '');
	if (host === 'github.com') return url.pathname.includes('/commit/') ? 'github-commit' : 'github';
	return host.split('.').slice(-2, -1)[0] || 'external';
}

/**
 * Svelte action: track how a page is used. opts: {page, submission}.
 * @param {HTMLElement} root
 * @param {{page: string, submission?: number|null}} opts
 */
export function usage(root, opts) {
	let o = opts;
	const at = () => ({ page: o.page, submission: o.submission ?? null });
	const edited = new Set();
	const shown = new Map(); // view name → ms on screen
	const since = new Map(); // view name → when it last came on screen
	const onScreen = new Set(); // view names at least half on screen now

	track('page', o.page, at());

	function onClick(e) {
		const el = /** @type {HTMLElement} */ (e.target).closest?.('a[href], button[data-track], [data-track-tab]');
		if (!el || !root.contains(el)) return;
		if (el.matches('[data-track-tab]')) track('panel', 'tab.' + el.getAttribute('data-track-tab'), at());
		else if (el.tagName === 'A') track('link', el.getAttribute('data-track') || linkName(el), at());
		else track('action', el.getAttribute('data-track'), at());
	}
	// toggle doesn't bubble, so listen as it goes down.
	function onToggle(e) {
		const el = /** @type {HTMLElement} */ (e.target);
		if (el.tagName === 'DETAILS' && el.hasAttribute('data-track') && /** @type {HTMLDetailsElement} */ (el).open) {
			track('panel', el.getAttribute('data-track'), at());
		}
	}
	function onChange(e) {
		const el = /** @type {HTMLElement} */ (e.target).closest?.('[data-track]');
		if (!el || el.tagName === 'A' || el.tagName === 'BUTTON' || el.tagName === 'DETAILS') return;
		const name = el.getAttribute('data-track');
		if (edited.has(name)) return;
		edited.add(name);
		track('edit', name, at());
	}

	// Views: time each part is at least half on screen, while the page is visible.
	const io = new IntersectionObserver(
		(entries) => {
			const now = performance.now();
			for (const en of entries) {
				const name = /** @type {HTMLElement} */ (en.target).getAttribute('data-track-view');
				// Seen: half of it on screen, or, for a part taller than that, enough
				// to fill half the window.
				const seen = en.isIntersecting &&
					en.intersectionRect.height >= 0.5 * Math.min(en.boundingClientRect.height, en.rootBounds?.height ?? innerHeight);
				if (seen) onScreen.add(name);
				else onScreen.delete(name);
				if (seen && document.visibilityState === 'visible') since.has(name) || since.set(name, now);
				else stop(name, now);
			}
		},
		{ threshold: [0, 0.1, 0.25, 0.5, 0.75, 1] }
	);
	function stop(name, now) {
		if (!since.has(name)) return;
		shown.set(name, (shown.get(name) ?? 0) + now - since.get(name));
		since.delete(name);
	}
	const watched = new Set();
	function watch() {
		// Parts that left the page (another tab) stop counting.
		for (const el of watched) {
			if (root.contains(el)) continue;
			const name = el.getAttribute('data-track-view');
			io.unobserve(el);
			watched.delete(el);
			onScreen.delete(name);
			stop(name, performance.now());
		}
		for (const el of root.querySelectorAll('[data-track-view]')) {
			if (!watched.has(el)) {
				watched.add(el);
				io.observe(el);
			}
		}
	}
	// Parts come and go (tabs), so look again when the page changes.
	const mo = new MutationObserver(watch);
	mo.observe(root, { childList: true, subtree: true });
	watch();

	function report() {
		const now = performance.now();
		for (const name of [...since.keys()]) stop(name, now);
		for (const [name, ms] of shown) if (ms >= 1000) track('view', name, { ...at(), ms });
		shown.clear();
	}
	function onVisibility() {
		if (document.visibilityState === 'hidden') {
			report();
			flush();
		} else {
			const now = performance.now();
			for (const name of onScreen) since.set(name, now);
		}
	}

	root.addEventListener('click', onClick, true);
	root.addEventListener('toggle', onToggle, true);
	root.addEventListener('change', onChange, true);
	document.addEventListener('visibilitychange', onVisibility);

	return {
		update(next) {
			// Another ship in the same page: close this one's views, start over.
			if (next.page === o.page && next.submission === o.submission) return;
			report();
			edited.clear();
			o = next;
			track('page', o.page, at());
		},
		destroy() {
			report();
			flush();
			io.disconnect();
			mo.disconnect();
			root.removeEventListener('click', onClick, true);
			root.removeEventListener('toggle', onToggle, true);
			root.removeEventListener('change', onChange, true);
			document.removeEventListener('visibilitychange', onVisibility);
		}
	};
}
