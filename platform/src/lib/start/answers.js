// What someone has answered on /start so far. It stays in this tab
// (sessionStorage) until they've signed in and the backend has it, so going
// to Hack Club Auth and back, or reloading, loses nothing.
const KEY = 'crossroads:ticket';

export const blank = () => ({
	destination: '', // 'trip' or 'shop'
	category: '', // a project category, or 'hardware'
	journal_mode: '', // how a hardware project tracks its time
	name: '',
	unsure: false, // they don't know what they're building yet
	weekly_hours: 0,
	punch: '',
	signing: false // gone to sign in: send the answers on the way back
});

export function load() {
	try {
		return { ...blank(), ...JSON.parse(sessionStorage.getItem(KEY)) };
	} catch {
		return blank();
	}
}

export function save(answers) {
	try {
		sessionStorage.setItem(KEY, JSON.stringify(answers));
	} catch {} // private windows can refuse; the page still works until it's left
}

export function clear() {
	try {
		sessionStorage.removeItem(KEY);
	} catch {}
}

/** The first question still to answer, 1 to 4, or 5 when they all are. */
export function firstOpen(a) {
	if (!a.destination) return 1;
	if (!a.unsure && (!a.name.trim() || (a.category === 'hardware' && !a.journal_mode))) return 2;
	if (!a.weekly_hours) return 3;
	if (!a.punch) return 4;
	return 5;
}

/** What a new project's category means to the API, and for hardware, how it tracks its time. */
export const kindOf = (category, journal_mode) => (category === 'hardware' ? { hardware: true, journal_mode } : category ? { category } : {});

/** The body of POST /onboarding. */
export function toBody(a) {
	const body = { destination: a.destination, weekly_hours: a.weekly_hours, punch: a.punch };
	if (!a.unsure) body.project = { name: a.name.trim(), ...kindOf(a.category, a.journal_mode) };
	return body;
}
