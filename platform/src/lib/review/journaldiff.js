// A GitHub-style diff of two texts, for comparing a ship's JOURNAL.md with the
// last ship's: the lines that changed (jsdiff), and in a changed line, the
// words that changed.
import { diffLines, diffWordsWithSpace } from 'diff';

const split = (value) => value.replace(/\n$/, '').split('\n');

// journalDiff returns runs: { type: 'same', lines } with each line a string,
// or { type: 'add' | 'del', lines } with each line a list of parts
// { text, changed }, changed marking the words that changed in it.
export function journalDiff(before, after) {
	const runs = [];
	let gone = null; // the lines just removed, which added ones after them replace
	// A newline at the end, or Windows' line endings, aren't changes.
	for (const c of diffLines(before, after, { ignoreNewlineAtEof: true, stripTrailingCr: true })) {
		const lines = split(c.value);
		if (!c.added && !c.removed) runs.push({ type: 'same', lines });
		else runs.push({ type: c.added ? 'add' : 'del', lines: lines.map((text) => [{ text }]) });
		// Pair replaced lines up and mark the words that changed.
		for (let j = 0; c.added && gone && j < Math.min(gone.length, lines.length); j++) {
			const words = diffWordsWithSpace(gone[j][0].text, lines[j]);
			gone[j] = words.filter((w) => !w.added).map((w) => ({ text: w.value, changed: w.removed }));
			runs.at(-1).lines[j] = words.filter((w) => !w.removed).map((w) => ({ text: w.value, changed: w.added }));
		}
		gone = c.removed ? runs.at(-1).lines : null;
	}
	return runs;
}
