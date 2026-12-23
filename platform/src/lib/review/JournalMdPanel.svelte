<script>
	// A JOURNAL.md mode ship's JOURNAL.md at the commit it pinned, read with
	// GET /api/journal-md/{sha} (backend/api/journalmd.go), which Cloudflare
	// caches: a commit never changes. What changed since the last ship (or
	// since nothing, for the first) as a GitHub-style diff of the text, or the
	// whole file as GitHub renders it (GET /api/journal-md/{sha}/html), its
	// pictures and links from the repo at that commit.
	import { date, hours } from '#lib/format.js';
	import 'github-markdown-css/github-markdown-dark.css';
	import { renderUser, sanitize } from '#lib/userMarkdown.js';
	import { journalDiff } from './journaldiff.js';

	// journalMd: {repo, commit, last: {commit, submitted_at} | null}, from the
	// review page; earlier: the project's approved ships before this one.
	let { journalMd, earlier = [] } = $props();

	let text = $state(null); // [this ship's as GitHub renders it, and to compare, if there's a last ship: this ship's, the last ship's]
	let path = $state('JOURNAL.md'); // its name in the repo, which can be journal.md
	let error = $state('');
	let lastError = $state(''); // the last ship's couldn't be read, so there's nothing to compare
	let view = $state('changes');
	let opened = $state(new Set()); // unchanged runs shown in full, by index

	const read = async (sha, html = false) => {
		const res = await fetch(`/api/journal-md/${sha}${html ? '/html' : ''}`);
		if (res.ok) {
			if (sha === journalMd.commit) path = res.headers.get('X-Journal-Path') || path;
			return res.text();
		}
		const data = await res.json().catch(() => null);
		throw new Error(data?.error ?? `Something went wrong (${res.status}).`);
	};

	// GitHub doesn't render a file over 1 MB, so that's done here, plainer.
	const readRendered = (sha) => read(sha, true).catch(async () => `<div class="markdown-body">${renderUser(await read(sha))}</div>`);

	// By commit: the review page makes a new journalMd each time it reloads.
	const commit = $derived(journalMd.commit);
	const lastCommit = $derived(journalMd.last?.commit);
	$effect(() => {
		let current = true;
		text = null;
		error = lastError = '';
		const last = lastCommit && read(lastCommit).catch((e) => void (current && (lastError = e.message)));
		Promise.all([readRendered(commit), ...(lastCommit ? [read(commit), last] : [])]).then(
			(t) => current && ((text = t), (opened = new Set())),
			(e) => current && (error = e.message)
		);
		return () => (current = false);
	});

	const fileURL = $derived(`${journalMd.repo}/blob/${journalMd.commit}/${path}`);
	// Pictures and links relative to the repo, like photos/board.jpg, go to the
	// repo at the commit.
	const repo = $derived({
		src: `https://raw.githubusercontent.com/${journalMd.repo.replace('https://github.com/', '')}/${journalMd.commit}/`,
		href: `${journalMd.repo}/blob/${journalMd.commit}/`
	});
	const comparable = $derived(!!journalMd.last && !lastError);
	const runs = $derived(text && comparable ? journalDiff(text[2], text[1]) : []);
	const added = $derived(runs.reduce((n, r) => n + (r.type === 'add' ? r.lines.length : 0), 0));
	const removed = $derived(runs.reduce((n, r) => n + (r.type === 'del' ? r.lines.length : 0), 0));
	const since = $derived(journalMd.last && `the ship submitted ${date(journalMd.last.submitted_at)}`);
	// Approved ships from before it had a JOURNAL.md were reviewed on
	// Hackatime: what they paid for mustn't be counted again.
	const paid = $derived(earlier.reduce((t, s) => t + (s.approved_seconds ?? 0), 0));
	const lastPaid = $derived(earlier.reduce((l, s) => (!l || s.counted_at > l.counted_at ? s : l), null));
	const plural = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;
</script>

{#if error}
	<p class="small muted" role="alert">Couldn't load the JOURNAL.md: {error} Read it on <a href={fileURL} target="_blank" rel="noreferrer">GitHub</a>.</p>
{:else if !text}
	<p class="small muted" role="status">Reading the JOURNAL.md…</p>
{:else}
	<div class="stack">
		<p class="small muted">
			The <a href={fileURL} target="_blank" rel="noreferrer">{path}</a> at commit <code>{journalMd.commit.slice(0, 7)}</code>, when this was submitted. Approve the hours it shows for the new work.
		</p>
		<!-- A first JOURNAL.md ship has nothing to compare with: it's all new. -->
		{#if comparable}
			<div class="tabs" role="group" aria-label="Show">
				<button class:active={view === 'changes'} aria-pressed={view === 'changes'} onclick={() => (view = 'changes')}>Changes</button>
				<button class:active={view === 'whole'} aria-pressed={view === 'whole'} onclick={() => (view = 'whole')}>Whole file</button>
			</div>
		{/if}

		{#if view === 'whole' || !comparable}
			{#if lastError}
				<p class="callout info small">Can't show what changed since {since}: the JOURNAL.md it was reviewed on couldn't be read. This is the whole file, so only count the work after that ship.</p>
			{/if}
			{#if !journalMd.last && lastPaid}
				<p class="callout info small">Earlier ships were reviewed on Hackatime ({hours(paid)} approved, the last on {date(lastPaid.counted_at)}): only count the work after that.</p>
			{:else if !journalMd.last}
				<p class="small muted">No ship of this project with a JOURNAL.md came before this, so all of it is new.</p>
			{/if}
			<div class="rendered">{@html sanitize(text[0], repo)}</div>
		{:else if !added && !removed}
			<p class="muted">Nothing changed in the JOURNAL.md since {since}.</p>
		{:else}
			<p class="small muted">Since {since}: {plural(added, 'line')} added, {plural(removed, 'line')} removed.</p>
			<div class="diff">
				{#each runs as run, i (i)}
					{#if run.type === 'same'}
						{#if opened.has(i) || run.lines.length <= 4}
							{#each run.lines as line, j (j)}<div class="line">{line}</div>{/each}
						{:else}
							<button class="link small muted" onclick={() => (opened = new Set(opened).add(i))}>{plural(run.lines.length, 'unchanged line')}: show</button>
						{/if}
					{:else}
						{#each run.lines as parts, j (j)}
							<div class="line {run.type}">{#each parts as part, k (k)}{#if part.changed}<mark>{part.text}</mark>{:else}{part.text}{/if}{/each}</div>
						{/each}
					{/if}
				{/each}
			</div>
		{/if}
	</div>
{/if}

<style>
	/* GitHub's look (github-markdown-css) on our background, as wide as on
	   GitHub, and not the site's own table sizes (app.css). Heading permalink
	   icons are hidden: the stylesheet predates GitHub's markup for them. */
	.rendered :global(.markdown-body) { background: transparent; font-size: 16px; font-size-adjust: none; max-width: 980px; }
	/* Its colours are GitHub's dark ones, so on the review page's light theme
	   it keeps GitHub's dark background to stay readable. */
	:global(.review-page[data-theme='light']) .rendered :global(.markdown-body) { background: #0d1117; padding: 16px 20px; border-radius: 8px; }
	.rendered :global(.markdown-body :is(table, th, td)) { font-size: inherit; }
	.rendered :global(.markdown-body tr:last-child td) { border-bottom: 1px solid #3d444d; }
	.rendered :global(.markdown-body thead th) { background: transparent; font-weight: 600; }
	.rendered :global(.markdown-body :is(th, td)[align='right']) { text-align: right; }
	.rendered :global(.markdown-body :is(th, td)[align='center']) { text-align: center; }
	/* Out of sight at the heading's top, not gone: links to a heading go to it. */
	.rendered :global(.markdown-heading) { position: relative; }
	.rendered :global(.markdown-heading .anchor) { position: absolute; top: 0; left: 0; visibility: hidden; scroll-margin-top: 60px; }
	.rendered :global(.js-render-enrichment-loader) { display: none; } /* the spinner GitHub's script swaps for a diagram */
	.rendered :global(img) { height: auto; } /* width="" without style="" would stretch it */
	.tabs { margin: 0; }
	.tabs button { font-size: 20px; }
	/* Like GitHub's: changed lines tinted, the words that changed in them brighter. */
	.diff { font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 14px; border-radius: 4px; overflow: hidden; }
	.line { padding: 1px 12px 1px 26px; white-space: pre-wrap; overflow-wrap: anywhere; min-height: 1.4em; position: relative; }
	.line::before { position: absolute; left: 10px; opacity: 0.7; }
	.add { background: rgb(141 223 75 / 0.12); }
	.add::before { content: '+'; }
	.del { background: rgb(255 107 85 / 0.12); }
	.del::before { content: '−'; }
	mark { color: inherit; border-radius: 2px; }
	.add mark { background: rgb(141 223 75 / 0.4); }
	.del mark { background: rgb(255 107 85 / 0.4); }
	.link { background: none; border: 0; padding: 2px 26px; text-align: left; cursor: pointer; font: inherit; text-decoration: underline; }
</style>
