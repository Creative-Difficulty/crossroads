<script>
	// One journal entry, as the maker's project page and the reviewer's Journal
	// tab show it: title, date and time, then its writing. children go under it
	// (the maker's Edit and Delete). compact sets it at the review page's
	// smaller scale.
	import { hours, date } from './format.js';
	import Markdown from './Markdown.svelte';

	let { entry, shipped = false, compact = false, children } = $props();
</script>

<article class="entry" class:compact>
	<header class="entry-head">
		<h3>{entry.title}</h3>
		<p class="entry-meta">
			<span>{date(entry.created_at, { year: 'numeric' })}</span>
			<span class="badge">{hours(entry.seconds)}</span>
			{#if shipped}<span class="badge good">Shipped</span>{/if}
		</p>
	</header>
	<Markdown source={entry.body} />
	{@render children?.()}
</article>

<style>
	/* Its title well above the writing (40px against 24px), and the date,
	   time and state under it, small and quiet. */
	.entry { display: flex; flex-direction: column; gap: 14px; padding-top: 28px; font-size: 24px; border-top: 1px solid color-mix(in srgb, currentColor 15%, transparent); }
	.entry-head { display: flex; flex-direction: column; gap: 6px; }
	.entry-head h3 { font-size: 40px; overflow-wrap: anywhere; }
	.entry-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; font-size: 20px; color: var(--muted); }
	.compact { gap: 10px; padding-top: 20px; font-size: 17px; }
	.compact h3 { font-size: 24px; }
	.compact .entry-meta { font-size: 15px; }
	.compact .entry-meta .badge { font-size: 15px; }
</style>
