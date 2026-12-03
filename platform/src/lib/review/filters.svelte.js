// The review queue's filters, search and order (/review). The filters and
// order are kept in this browser, so a reviewer's picks are still there next
// time. Next keeps to the categories and languages, from the queue and from
// a ship's page alike; the search and the order only change the list. The
// hardware queue has filters of its own, since its categories aren't the
// others'.
const KEY = 'crossroads.reviewQueue';

function saved() {
	try {
		return JSON.parse(localStorage.getItem(KEY)) ?? {};
	} catch {
		return {};
	}
}

const s = saved();
const picks = (f) => ({
	categories: f?.categories ?? [], // '' is uncategorized
	languages: f?.languages ?? [] // '' is no language known
});
export const queueFilters = $state({
	...picks(s), // the review, fraud check and HQ queues
	hardware: picks(s.hardware),
	search: '',
	sort: s.sort ?? null // { key, desc }, or null for the queue's own order
});

export function saveQueueFilters() {
	try {
		const { categories, languages, hardware, sort } = queueFilters;
		localStorage.setItem(KEY, JSON.stringify({ categories, languages, hardware, sort }));
	} catch {
		// Private windows and blocked storage: the picks just won't stay.
	}
}

// The categories and languages picked for a queue (a stage's key).
export const filtersFor = (stage) => (stage === 'hardware' ? queueFilters.hardware : queueFilters);
// What POST /review/next is sent besides the stage.
export function nextFilters(stage) {
	const f = filtersFor(stage);
	return { categories: f.categories, languages: f.languages };
}
export function filtering(stage) {
	const f = filtersFor(stage);
	return f.categories.length > 0 || f.languages.length > 0;
}
