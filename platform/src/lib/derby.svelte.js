// Which of the review derby's two panes on Home have been put away, shared
// by them and the horseshoe that brings them back (DerbyPick.svelte,
// DerbyStatus.svelte, DerbyHorseshoe.svelte). Each remembers the week it was
// put away in (the derby's week_start), so a new week starts with both out.
//
// The board to pick from is only put off for this tab: it comes down again
// the next time they open Home in a new one, since they still have a pick to
// make. Their pick's rank stays dismissed for the week.
const LATER = 'crossroads.derby.later';
const DISMISSED = 'crossroads.derby.dismissed';

function read(storage, key) {
	try {
		return globalThis[storage]?.getItem(key) ?? null;
	} catch {
		return null;
	}
}
function write(storage, key, week) {
	try {
		if (week) globalThis[storage].setItem(key, week);
		else globalThis[storage].removeItem(key);
	} catch {
		// only for this visit, then, which is fine
	}
}

export const away = $state({ pick: read('sessionStorage', LATER), status: read('localStorage', DISMISSED) });

export function putOffPick(week) {
	away.pick = week;
	write('sessionStorage', LATER, week);
}
export function dismissStatus(week) {
	away.status = week;
	write('localStorage', DISMISSED, week);
}
// The horseshoe: whatever was put away comes back.
export function retrieve() {
	putOffPick(null);
	dismissStatus(null);
}
