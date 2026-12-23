<script>
	// How a hardware project tracks its time (journal_mode), which its maker
	// can switch until the project's committed to it: a journal on
	// Crossroads, Lapse / Hackatime (its linked Hackatime projects, like
	// software), or the JOURNAL.md in its repo, which is only for bringing in
	// projects from other YSWS programs, so it gets the smaller card. Three
	// cards that work like radio buttons.
	import NotebookPen from '@lucide/svelte/icons/notebook-pen';
	import Timer from '@lucide/svelte/icons/timer';
	import FileCode from '@lucide/svelte/icons/file-code';
	import Check from '@lucide/svelte/icons/check';

	let { mode = $bindable('crossroads') } = $props();
	// Each radio is named by its card's title and described by its text, not
	// read out as the whole card.
	const uid = $props.id();
</script>

{#snippet head(value, Icon, title, note)}
	<input class="visually-hidden" type="radio" name="journal_mode" {value} bind:group={mode} aria-labelledby="{uid}-{value}" aria-describedby="{uid}-{value}-text" />
	<span class="mode-head">
		<span class="mode-icon"><Icon size={30} aria-hidden="true" /></span>
		<b id="{uid}-{value}">{title}</b>
		{#if note}<span class="legacy">{note}</span>{/if}
		{#if mode === value}<span class="tick"><Check size={22} aria-hidden="true" /></span>{/if}
	</span>
{/snippet}

<!-- The grid is a div, not the fieldset: Chrome leaves a grid fieldset in a
     size container unlaid-out after the container's width changes (a
     scrollbar appearing), so the cards vanished. -->
<fieldset class="picker">
	<legend class="visually-hidden">How you'll track your time</legend>
	<div class="modes">
	<label class="mode" class:picked={mode === 'crossroads'}>
		{@render head('crossroads', NotebookPen, 'Journal on Crossroads')}
		<ul id="{uid}-crossroads-text">
			<li>Write an entry on the project page each time you work on it.</li>
			<li>Add pictures and videos of what you made as you go.</li>
			<li>Each entry says how long it took, and that's the time you ship.</li>
		</ul>
	</label>
	<label class="mode" class:picked={mode === 'hackatime'}>
		{@render head('hackatime', Timer, 'Lapse / Hackatime')}
		<ul id="{uid}-hackatime-text">
			<li>Record timelapses of your work with Lapse, or track it with Hackatime.</li>
			<li>Link the Hackatime project your time goes to.</li>
			<li>Reviewers see your Hackatime time.</li>
		</ul>
		<a class="lapse-link" href="https://lapse.hackclub.com" target="_blank" rel="noreferrer">lapse.hackclub.com</a>
	</label>
	<label class="mode import" class:picked={mode === 'journal_md'}>
		{@render head('journal_md', FileCode, 'JOURNAL.md', 'Import only')}
		<p id="{uid}-journal_md-text">For bringing in a project you started earlier or in another YSWS, with a JOURNAL.md in a public GitHub repo: named JOURNAL.md (any capitalisation), in its main folder. Reviewers read it and set the hours. <strong>New projects should journal on Crossroads or use Lapse / Hackatime.</strong></p>
	</label>
	</div>
</fieldset>

<style>
	/* It stacks by its own width, wherever it's put: a form, or half the
	   project page. */
	.picker { container-type: inline-size; margin: 0; padding: 0; border: 0; min-width: 0; }
	/* The two usual ways side by side, the import-only one under them. */
	.modes {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 16px;
	}
	.mode {
		display: flex;
		flex-direction: column;
		gap: 12px;
		padding: 20px 22px 22px;
		background: var(--navy);
		border-radius: 16px;
		box-shadow: inset 0 0 0 2px var(--navy-edge);
		position: relative;
		cursor: pointer;
		transition: box-shadow 0.15s;
	}
	.mode:hover { box-shadow: inset 0 0 0 2px var(--muted); }
	.mode.picked { box-shadow: inset 0 0 0 3px var(--light); }
	.mode:has(input:focus-visible) { outline: 2px solid var(--light); outline-offset: 3px; }
	/* Wraps on narrow cards: the pill, then the title, go under the icon. */
	.mode-head { display: flex; flex-wrap: wrap; align-items: center; gap: 14px; font-size: 28px; }
	.mode-head b { font-weight: 400; }
	.mode-icon {
		display: grid;
		place-items: center;
		flex: none;
		width: 52px;
		height: 52px;
		background: var(--navy-deep);
		border-radius: 12px;
	}
	/* On the card's corner, so it never pushes the title onto two lines. */
	.tick {
		position: absolute;
		top: -10px;
		right: -10px;
		display: grid;
		place-items: center;
		width: 34px;
		height: 34px;
		color: var(--navy-deep);
		background: var(--light);
		border-radius: 50%;
	}
	/* As big as the form's other notes. */
	.mode ul { display: grid; gap: 8px; margin: 0; padding-left: 26px; font-size: 24px; }
	.mode p { margin: 0; font-size: 24px; color: var(--muted); }
	.mode p strong { display: block; margin-top: 8px; font-weight: 700; color: var(--text); }
	.mode.import { grid-column: 1 / -1; }
	.lapse-link { align-self: flex-start; font-size: 24px; color: var(--text); }
	.legacy {
		padding: 2px 10px;
		font-size: 16px;
		white-space: nowrap;
		color: var(--muted);
		background: var(--navy-deep);
		border-radius: 999px;
	}
	.visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }

	/* Side by side only where both cards have room for their titles. */
	@container (max-width: 860px) {
		.modes { grid-template-columns: 1fr; }
	}
</style>
