<script>
	// The box on a profile its owner fills with their own HTML and CSS
	// (backend/api/profilebox.go), drawn in a sandboxed frame so it can only
	// look like something:
	// - sandbox with no permissions: no scripts, forms, pop-ups or leaving the
	//   frame, and a unique origin, so nothing in it can reach the viewer's
	//   session or the page around it;
	// - a Content-Security-Policy that loads nothing from other sites (which
	//   would tell them who's looking): styles written inline, pictures as
	//   data: URLs or from Crossroads' own uploads (on this site, or in R2);
	// - and before it's drawn, the tags that could still go somewhere are
	//   taken out (meta refreshes, links' destinations and the like).
	import { page } from '$app/state';
	import { session } from './session.svelte.js';

	let {
		html,
		title, // for screen readers: whose box it is
		width = 345,
		height = 149
	} = $props();

	// Taken out entirely; links keep their text but lose where they go.
	const DROP = 'script, noscript, meta, base, link, iframe, frame, frameset, object, embed, applet, form, portal, template, set, animate[attributeName*="href" i]';
	function clean(source) {
		const doc = new DOMParser().parseFromString(source, 'text/html'); // inert: runs and loads nothing
		doc.querySelectorAll(DROP).forEach((el) => el.remove());
		doc.querySelectorAll('[href], [xlink\\:href], [ping], [action], [formaction]').forEach((el) => {
			for (const attr of ['href', 'xlink:href', 'ping', 'action', 'formaction']) el.removeAttribute(attr);
		});
		const styles = [...doc.head.querySelectorAll('style')].map((s) => s.outerHTML).join('');
		return styles + doc.body.innerHTML;
	}

	// Uploads are on this site at /uploads/ (older ones, and all of them without
	// R2), or in R2 at the address the backend gives as uploads_url.
	const csp = $derived(`default-src 'none'; style-src 'unsafe-inline'; img-src data: ${page.url.origin}/uploads/ ${session.me?.uploads_url ?? ''}; font-src data:`);
	const srcdoc = $derived(
		`<!doctype html><html><head><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${csp}">` +
			`<style>html{font:15px/1.4 Georgia,'Times New Roman',serif;color:#2b2522}body{margin:8px;overflow-wrap:anywhere}img{max-width:100%}</style>` +
			`</head><body>${typeof DOMParser === 'undefined' ? '' : clean(html)}</body></html>`
	);
</script>

<iframe class="profile-box" sandbox="" referrerpolicy="no-referrer" loading="lazy" {title} {srcdoc} style="width: {width}px; height: {height}px"></iframe>

<style>
	.profile-box { display: block; border: 0; background: transparent; color-scheme: light; }
</style>
