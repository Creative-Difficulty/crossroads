// The review queue's filters, search and order (/review). The filters and
// order are kept in this browser, so a reviewer's picks are still there next
// time. Next keeps to the categories and languages, from the queue and from
// a ship's page alike; the search and the order only change the list.
const KEY = 'crossroads.reviewQueue';

function saved() {
	try {
		return JSON.parse(localStorage.getItem(KEY)) ?? {};
	} catch {
		return {};
	}
}

const s = saved();
export const queueFilters = $state({
	categories: s.categories ?? [], // '' is uncategorized
	languages: s.languages ?? [], // '' is no language known
	search: '',
	sort: s.sort ?? null // { key, desc }, or null for the queue's own order
});

export function saveQueueFilters() {
	try {
		localStorage.setItem(KEY, JSON.stringify({ categories: queueFilters.categories, languages: queueFilters.languages, sort: queueFilters.sort }));
	} catch {
		// Private windows and blocked storage: the picks just won't stay.
	}
}

// What POST /review/next is sent besides the stage.
export const nextFilters = () => ({ categories: queueFilters.categories, languages: queueFilters.languages });
export const filtering = () => queueFilters.categories.length > 0 || queueFilters.languages.length > 0;
