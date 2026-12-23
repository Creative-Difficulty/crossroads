// What MarkdownEditor's toolbar and keys do to the writing, ported from Hack
// Club's Fallout (hackclub/fallout, app/frontend/components/shared/
// MarkdownEditor.tsx). Each takes the text and the selection (start, end)
// and returns { value, start, end }: the new text and what to select in it.
// Doing a formatting again takes it off.

const isInsideWord = (value, pos) => pos > 0 && pos < value.length && /\w/.test(value[pos - 1]) && /\w/.test(value[pos]);

function wordAround(value, pos) {
	let start = pos;
	let end = pos;
	while (start > 0 && /\w/.test(value[start - 1])) start--;
	while (end < value.length && /\w/.test(value[end])) end++;
	return [start, end];
}

// Whether mark ends at from and starts again at to.
const marked = (value, from, to, mark) => from >= mark.length && value.slice(from - mark.length, from) === mark && value.startsWith(mark, to);
// The new text, with the cursor at at.
const caret = (value, at) => ({ value, start: at, end: at });

// Bold, italic: mark around the selection, or the word the cursor is in.
export function wrap(value, start, end, mark) {
	const n = mark.length;
	let [from, to] = [start, end];
	let on = marked(value, from, to, mark);
	if (!on && start === end && isInsideWord(value, start)) {
		[from, to] = wordAround(value, start);
		on = marked(value, from, to, mark);
		const word = value.slice(from, to);
		// Marks that are word characters themselves, like _hello_.
		if (!on && word.length > 2 * n && word.startsWith(mark) && word.endsWith(mark)) [from, to, on] = [from + n, to - n, true];
	}
	const inner = value.slice(from, to);
	const by = on ? -n : n;
	return { value: on ? value.slice(0, from - n) + inner + value.slice(to + n) : value.slice(0, from) + mark + inner + mark + value.slice(to), start: start + by, end: end + by };
}

// A ``` block around the selection, or the word the cursor is in, on lines of its own.
export function codeBlock(value, start, end) {
	let [from, to] = [start, end];
	if (start === end && isInsideWord(value, start)) [from, to] = wordAround(value, start);
	const content = value.slice(from, to).trim();
	const before = value.slice(0, from).replace(/[^\S\n]+$/, '');
	const after = value.slice(to).replace(/^[^\S\n]+/, '');
	const lead = before && !before.endsWith('\n\n') ? (before.endsWith('\n') ? '\n' : '\n\n') : '';
	const trail = after && !after.startsWith('\n\n') ? (after.startsWith('\n') ? '\n' : '\n\n') : '';
	return caret(`${before}${lead}\`\`\`\n${content}\n\`\`\`${trail}${after}`, before.length + lead.length + 4 + content.length);
}

// Starts each selected line with mark ("> ", "- ", "### "), or takes it off.
// Without a mark: 1., 2., … and renumbers the list after it when taken off.
export function prefixLines(value, start, end, mark) {
	const number = /^\d+\. /;
	const lineStart = value.lastIndexOf('\n', start - 1) + 1;
	const lineEnd = value.indexOf('\n', Math.max(end - 1, lineStart));
	const sliceEnd = lineEnd === -1 ? value.length : lineEnd;
	let lines = value.slice(lineStart, sliceEnd).split('\n');
	let rest = value.slice(sliceEnd);
	if (mark) lines = lines.map((line) => (line.startsWith(mark) ? line.slice(mark.length) : mark + line));
	else if (!lines.every((line) => number.test(line))) lines = lines.map((line, i) => `${i + 1}. ${line.replace(number, '')}`);
	else {
		lines = lines.map((line) => line.replace(number, ''));
		let n = 1;
		rest = rest.replace(/^(\n\d+\. .*)+/, (list) => list.replace(/^\d+\. /gm, () => `${n++}. `));
	}
	const joined = lines.join('\n');
	return caret(value.slice(0, lineStart) + joined + rest, lineStart + joined.length);
}

// [selection](url) with "url" selected, or [](url) with the cursor in the brackets.
export function link(value, start, end) {
	const picked = value.slice(start, end);
	const next = value.slice(0, start) + `[${picked}](url)` + value.slice(end);
	if (picked) return { value: next, start: start + picked.length + 3, end: start + picked.length + 6 };
	return caret(next, start + 1);
}

// Tab in a list item nests it in the item above, as far in as that one's
// writing starts; a numbered one starts its own list at 1. Shift+Tab brings it
// back out to the item it's in, numbered after it. null when there's nowhere to
// go, so Tab leaves the writing and nobody using the keyboard gets stuck in it.
export function indent(value, start, end, outdent) {
	const lineStart = value.lastIndexOf('\n', start - 1) + 1;
	const [head, spaces, mark] = value.slice(lineStart).match(/^( *)([-*+]|\d+\.) /);
	const above = value.slice(0, lineStart).split('\n').reverse()
		.map((line) => line.match(/^( *)([-*+]|\d+\.) /))
		.find((item) => item && (outdent ? item[1].length < spaces.length : item[1].length <= spaces.length));
	const to = outdent ? (above?.[1] ?? '') : ' '.repeat(Math.max(above?.[0].length ?? 0, spaces.length));
	if (to === spaces) return null;
	let as = mark;
	if (above && /\d/.test(mark)) as = !outdent ? '1.' : /\d/.test(above[2]) ? `${parseInt(above[2]) + 1}.` : mark;
	const next = `${to}${as} `;
	const by = next.length - head.length;
	return { value: value.slice(0, lineStart) + next + value.slice(lineStart + head.length), start: Math.max(lineStart, start + by), end: Math.max(lineStart, end + by) };
}

// Whether the line pos is on is a list item ("- ", "* ", "1. ").
export function inListItem(value, pos) {
	const lineStart = value.lastIndexOf('\n', pos - 1) + 1;
	return /^ *([-*+]|\d+\.) /.test(value.slice(lineStart));
}

// Enter in a list item starts the next one ("- ", or "3. " after "2. "); in an
// empty one, it ends the list. null when the cursor isn't in a list item.
export function continueList(value, start, end) {
	if (start !== end) return null;
	const lineStart = value.lastIndexOf('\n', start - 1) + 1;
	const item = value.slice(lineStart, start).match(/^(\s*)([-*+]|(\d+)\.) +/);
	if (!item) return null;
	if (item[0].length === start - lineStart) return caret(value.slice(0, lineStart) + value.slice(start), lineStart);
	const next = `\n${item[1]}${item[3] ? `${Number(item[3]) + 1}.` : item[2]} `;
	return caret(value.slice(0, start) + next + value.slice(start), start + next.length);
}

export function fileSize(bytes) {
	if (bytes < 1024 * 1024) return `${Math.max(1, Math.round(bytes / 1024))} KB`;
	return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}
