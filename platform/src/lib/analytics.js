// Plausible (https://plausible.io), set up in app.html. Pageviews, outbound
// links, file downloads and form submissions are recorded by the script on
// its own; this file adds the custom events (set them up as goals in the
// Plausible dashboard to see them) and who's looking, by role only.
//
// No cookies, nothing anyone typed, no names, emails or ids: app.html turns
// ids and claim codes in URLs into placeholders before anything is sent.

const pending = 'crossroads:signin-pending';

/**
 * Record one custom event.
 * @param {string} name e.g. 'Project Shipped'
 * @param {Record<string, string|number|boolean>} [props] short values, never anything typed
 */
export function event(name, props) {
	if (typeof window === 'undefined' || typeof window.plausible !== 'function') return;
	try {
		window.plausible(name, props ? { props } : undefined);
	} catch {
		// Analytics never gets in the way.
	}
}

// Sent with every pageview and event (see customProperties in app.html), so
// the dashboard can split anything by participant, reviewer and admin.
export function setVisitor(me) {
	if (typeof window === 'undefined') return;
	window.__crossroadsVisitor = { role: me ? (me.role ?? 'participant') : 'signed-out' };
	try {
		if (me && sessionStorage.getItem(pending)) {
			sessionStorage.removeItem(pending);
			event('Signed In');
		}
	} catch {}
}

// Called just before the redirect to Hack Club Auth, so the first page they're
// signed in on can record that it worked.
export function signInStarted(from) {
	event('Sign In Started', { from });
	try {
		sessionStorage.setItem(pending, '1');
	} catch {}
}
