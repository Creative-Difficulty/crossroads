<script>
	// A Markdown page from src/content/docs/ (see #lib/docs.js).
	let { data } = $props();
</script>

<svelte:head><title>{data.title} · Crossroads</title></svelte:head>

<div class="stack">
	<h1>{data.title}</h1>
	<article class="card prose">{@html data.html}</article>
</div>

<style>
	/* Markdown from #lib/docs.js, styled on top of app.css's rules for the app's
	   other pages. Boxes (code, quotes, callouts, tables) share these values. */
	.prose { --box: var(--navy); --box-radius: 12px; --line: 1px solid rgb(255 255 255 / 0.15); display: block; font-size: 26px; max-width: 900px; }

	/* Spacing: app.css zeroes margins but h4-h6's (done below). The card's and
	   each box's padding is their first child's space. A loose list wraps
	   items in <p>s. */
	.prose > :global(* + *) { margin-top: 16px; }
	.prose :global(:is(blockquote, .callout) > * + *), .prose :global(li:has(> p) + li) { margin-top: 12px; }
	.prose > :global(:first-child), .prose :global(:is(blockquote, .callout) > :first-child) { margin-top: 0; }
	.prose :global(li > * + *) { margin-top: 8px; }
	.prose :global(hr) { margin-top: 32px; }

	/* Headings: the page title is the only h1, so # reads as an h2. Their line
	   boxes already leave room above the letters (Crimson renders ~0.76x), so
	   the margins stay close to a paragraph's. */
	.prose :global(:is(h1, h2)) { margin-top: 24px; }
	.prose :global(h1) { font-size: clamp(32px, 3.4vw, 48px); }
	.prose :global(h3) { margin-top: 20px; font-size: 32px; }
	.prose :global(:is(h4, h5, h6)) { margin: 16px 0 0; font-weight: 400; line-height: 1.1; }
	.prose :global(h4) { font-size: 28px; }
	.prose :global(:is(h5, h6)) { font-size: 26px; color: var(--muted); }

	/* Text: app.css flattens bold for Cute Font; links only have their underline.
	   Small print: an image's caption (a paragraph after it that is one italic
	   line, marked by #lib/docs.js) and the credits. */
	.prose :global(:is(strong, b, th)) { font-weight: 700; }
	.prose :global(a) { text-decoration: underline; text-underline-offset: 4px; }
	.prose :global(p:has(> img) + p.caption > em) { display: block; margin-top: -8px; font-size: 23px; color: var(--muted); }
	.prose :global(hr + p) { font-size: 23px; color: var(--muted); }

	/* Boxes. Callouts are <aside class="callout">; app.css's .callout border goes. */
	.prose :global(:is(pre, blockquote, .callout, table)) { border-radius: var(--box-radius); background: var(--box); text-shadow: none; }
	.prose :global(:is(pre, blockquote, .callout)) { display: block; margin-inline: 0; margin-bottom: 0; padding: var(--pad, 14px 20px); border: 0; }

	/* Code: inline code keeps .app-shell's font-size-adjust (app.css drops it, so
	   it outgrows the text), and goes darker inside a box. A pre sets its own
	   size, and tighter --pad to match it. */
	.prose :global(:not(pre) > code) { font-size: 1em; font-size-adjust: ex-height 0.32; background: var(--box); }
	.prose :global(:is(blockquote, .callout, table) :not(pre) > code) { background: var(--navy-deep); }
	.prose :global(pre) { --pad: 10px 14px; font: 15px/1.5 ui-monospace, monospace; font-size-adjust: none; overflow-x: auto; }
	.prose :global(pre code) { padding: 0; font-size: inherit; background: none; white-space: pre; }

	/* Lists and images: a task list's checkbox takes the bullet's place; images
	   in links are buttons and badges, at their own size. */
	.prose :global(:is(ul, ol)) { padding-left: 28px; }
	.prose :global(li:has(> input[type='checkbox'], > p > input[type='checkbox'])) { list-style: none; }
	.prose :global(li input[type='checkbox']) { margin: 0 8px 0 -28px; vertical-align: -2px; }
	.prose :global(img) { display: block; border-radius: var(--box-radius); }
	.prose :global(a img) { display: inline-block; height: 32px; width: auto; border-radius: 0; }

	/* Tables: equal columns, the header on --box rather than app.css's navy, and
	   --line drawn by cells (bottom and left; rounded corners need separate borders). */
	.prose :global(table) { font-size: inherit; table-layout: fixed; border-collapse: separate; border-spacing: 0; overflow: hidden; }
	.prose :global(:is(th, td)) { font-size: inherit; vertical-align: top; border-bottom: var(--line); background: none; }
	.prose :global(tr:last-child > td) { border-bottom: 0; }
	.prose :global(:is(th, td) + :is(th, td)) { border-left: var(--line); }
</style>
