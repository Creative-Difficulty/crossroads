// The departure-date poll above the train on Home (EventPoll.svelte, in the
// layout), and the line under the train on Home for taking a vote back.
//
// EventPoll keeps eventPoll.voted at the option they voted for once the poll
// has folded away for them (null while it's asking, or before it knows), and
// hands onRetract what to do when they take it back: open the poll again.
import { api } from './api.js';

export const eventPoll = $state({ voted: null });

let reopen = () => {};
export function onRetract(fn) {
	reopen = fn;
}

// DELETE /api/event-poll/vote, which answers with the poll, now without
// their vote.
export async function retractVote() {
	reopen(await api('DELETE', '/event-poll/vote'));
}
