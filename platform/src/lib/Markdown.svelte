<script>
	// Markdown people wrote (journal entries), made safe (userMarkdown.js) and
	// styled. The journal, the review page and the editor's preview all show
	// entries through this, so they look the same everywhere. Sizes and colours
	// follow the text around it; app.css zeroes margins and flattens bold.
	import { renderUser } from './userMarkdown.js';

	let { source = '', empty = '' } = $props();
</script>

<div class="markdown">{@html source.trim() ? renderUser(source) : `<p>${empty}</p>`}</div>

<style>
	.markdown { overflow-wrap: anywhere; }
	.markdown > :global(* + *) { margin-top: 0.5em; }
	/* Headings in the writing are sections, not titles: barely bigger than the
	   text, set apart by weight, so the entry's own title stays the biggest. */
	.markdown :global(:is(h1, h2, h3, h4)) { font-size: 1.1em; font-weight: 600; }
	.markdown :global(:is(strong, b)) { font-weight: 700; }
	.markdown :global(a) { text-decoration: underline; text-underline-offset: 4px; }
	.markdown :global(:is(img, video)) { display: block; max-width: 100%; height: auto; max-height: 520px; border-radius: 8px; }
	.markdown :global(:is(ul, ol)) { padding-left: 1.2em; }
	.markdown :global(blockquote) { margin: 0; padding: 4px 16px; border-left: 3px solid color-mix(in srgb, currentColor 40%, transparent); }
	.markdown :global(pre) { padding: 10px 14px; overflow-x: auto; background: color-mix(in srgb, currentColor 10%, transparent); border-radius: 8px; }
	.markdown :global(pre code) { padding: 0; background: none; }
	/* A wide table scrolls on its own, and its cells break between words,
	   not mid-word as the writing around it may. */
	.markdown :global(table) { display: block; overflow-x: auto; overflow-wrap: normal; font-size: inherit; }
</style>
