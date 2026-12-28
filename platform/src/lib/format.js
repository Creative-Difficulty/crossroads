// Time is seconds everywhere in the API; show hours.
export function hours(seconds) {
	if (seconds == null) return '–';
	// Under 3 minutes would show as 0.0h.
	if (seconds > 0 && seconds < 180) return `${Math.max(1, Math.round(seconds / 60))}m`;
	const h = seconds / 3600;
	return (Number.isInteger(h) ? h : h.toFixed(1)) + 'h';
}

// A position or length in real time, to the minute: "1h 05m", "12m".
export function clock(seconds) {
	const minutes = Math.round(seconds / 60), h = Math.floor(minutes / 60), m = minutes % 60;
	return h ? `${h}h ${String(m).padStart(2, '0')}m` : `${m}m`;
}

// How much a Lapse cut takes off (review/LapsePlayer.svelte): a stretch
// from–to, or an overall deflation of seconds estimated for the timelapse.
export const cutSeconds = (c) => (c.estimate ? c.seconds : c.to - c.from);

// How a hardware project tracks its time (journal_mode), by one name each,
// to its maker, and until when they can change it (projectkind.ModeFixed).
export const MODE_NAMES = { crossroads: 'your journal on Crossroads', journal_md: 'your JOURNAL.md', hackatime: 'Lapse / Hackatime' };
export const modeLock = (mode) =>
	`You can change it until ${{ crossroads: 'you write your first journal entry', hackatime: 'you link a Hackatime project', journal_md: 'your first ship' }[mode]}.`;

// What linking its first Hackatime project does to a hardware project, and to
// a software one, to its maker.
export const linkFixesMode = 'Once a Hackatime project is linked, this project tracks its time with Lapse / Hackatime for good.';
export const linkLocksType = "While a Hackatime project is linked, this project can't move to hardware.";

// Whether GET /projects/{id} has time that isn't shipped yet for it: a
// JOURNAL.md project's hours are only known once a reviewer sets them.
export const tracksTime = (p) => p.hackatime_projects.length > 0 || (p.hardware && p.journal_mode === 'crossroads');

// Where a ship's time comes from, to reviewers.
export const timeSource = (s) => (s.journal_md ? 'its JOURNAL.md' : s.journal ? 'its journal' : 'Hackatime');
// A project a reviewer moved to hardware keeps its Hackatime projects, which
// count for nothing there unless it tracks time with Lapse / Hackatime.
export const lockedNote = (names, one = names.length === 1) =>
	`${names.join(', ')} ${one ? 'stays' : 'stay'} locked to this project: no other project can use ${one ? 'it' : 'them'}, and ${one ? 'its' : 'their'} time doesn't count on this project.`;

export function date(iso, options) {
	if (!iso) return '–';
	return new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit', ...options });
}

// A UTC day from the API ("2026-11-06") as "Nov 6".
export function utcDay(day) {
	return new Date(day + 'T00:00:00Z').toLocaleDateString(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' });
}

// An Eastern day range from the API ("2026-11-23", "2026-11-25") as
// "Nov 23 – 25", "Nov 30 – Dec 2" or "Nov 23".
export function dayRange(first, last) {
	const part = (day, opts) => new Date(day + 'T00:00:00Z').toLocaleDateString(undefined, { ...opts, timeZone: 'UTC' });
	if (first === last) return part(first, { month: 'short', day: 'numeric' });
	const sameMonth = first.slice(0, 7) === last.slice(0, 7);
	return `${part(first, { month: 'short', day: 'numeric' })} – ${part(last, sameMonth ? { day: 'numeric' } : { month: 'short', day: 'numeric' })}`;
}

export function money(cents) {
	return cents == null ? '' : '$' + (cents / 100).toFixed(cents % 100 ? 2 : 0);
}

// What sort of thing a shop item is (category in backend/api/shop.go), for
// the shop's filters: the API's name for it, and what people see.
export const CATEGORIES = {
	peripherals: 'Peripherals',
	everyday: 'Everyday items',
	games: 'Games & consoles',
	hardware: 'Hardware supplies'
};

// What sort of thing a software project is (projectCategories in
// backend/api/projects.go): the API's name for it, and what people see.
export const PROJECT_CATEGORIES = {
	website: 'Website',
	webapp: 'Webapp',
	game: 'Game',
	cli: 'CLI',
	api: 'API',
	other: 'Other'
};
// Every category a project can have: hardware projects that are only CAD
// get one of their own (backend/api/cad.go), which nobody picks.
export const CATEGORY_LABELS = { ...PROJECT_CATEGORIES, cad: 'CAD' };

// The ticket's first batch; later batches cost more (the ticket's price in
// GET /shop/items says what it costs now).
export const GOAL_HOURS = 60;

// Stamps as approved hours at rate (session.me.stamps_per_hour): "65h".
export function stampHours(stamps, rate) {
	const h = Math.round((stamps / rate) * 10) / 10;
	return h + 'h';
}

// A hard-rejected project's hours are forfeit, along with its tickets.
export const approvedSeconds = (projects) => projects.reduce((t, p) => t + (p.resubmit_blocked ? 0 : p.approved_seconds), 0);

// A ship still in review: waiting for a reviewer, or approved by one and
// waiting for its final check (final_check) before stamps are paid.
export const inReview = (status) => status === 'pending' || status === 'final_check';

export const pending = (project) => inReview(project.submissions?.[0]?.status);

// The status a project shows: its latest submission, or "not shipped".
export function projectStatus(project) {
	const latest = project.submissions?.[0];
	if (!latest) return { label: 'Not shipped', tone: '' };
	return {
		pending: { label: 'In review', tone: 'info' },
		final_check: { label: 'Approved, final check', tone: 'info' },
		approved: { label: 'Approved', tone: 'good' },
		rejected: { label: 'Rejected', tone: 'warn' }
	}[latest.status];
}

// Someone's profile in the Hack Club Slack, by Slack ID. It opens in the
// Slack app if they have it.
export const slackProfile = (slackID) => `https://hackclub.slack.com/team/${slackID}`;

export const RARITIES = ['common', 'uncommon', 'rare', 'epic', 'legendary'];

// What a special stamp does once it's stuck on a project, in a few words and
// in a sentence.
export const EFFECTS = {
	none: { short: 'Collectible', long: "It's a collectible. It shows on your project for anyone who views it." },
	priority_review: { short: 'Priority review', long: 'The ship of this project in review gets priority review. If nothing is in review, the next ship does.' },
	stamp_multiplier: { short: '+10% tickets', long: 'Every ship of this project approved from now on earns 10% more tickets.' },
	shop_discount: { short: '10% off in the shop', long: "Stick it on something in the shop and it's 10% off the next time you buy it. Until then you can peel it off again." }
};
export const effectShort = (effect) => EFFECTS[effect]?.short ?? effect;

// The country of someone's Hack Club address, by name ("India"), or null.
// The shop only lists what can be sent there (backend/api/regions.go).
export function homeCountry(me) {
	const code = String(me?.address?.country ?? '').trim().toUpperCase();
	if (!/^[A-Z]{2}$/.test(code)) return null;
	try {
		return new Intl.DisplayNames(['en'], { type: 'region' }).of(code) ?? code;
	} catch {
		return code;
	}
}

// A count of reviews where a soft reject is a quarter of one: "12", "2¼".
/** @param {number} n */
export function reviewCount(n) {
	const whole = Math.floor(n + 1e-9);
	const part = { 1: '¼', 2: '½', 3: '¾' }[Math.round((n - whole) * 4)] ?? '';
	return whole || !part ? `${whole}${part}` : part;
}
