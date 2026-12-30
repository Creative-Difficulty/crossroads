<script>
	// The switch between the views inside one admin tab, such as Shop's.
	// boxes: [{ key: label }], each drawn as its own box. view: the open one's
	// key. onpick(key).
	let { boxes, view, label, onpick } = $props();
</script>

<div class="views" role="tablist" aria-label={label}>
	{#each boxes as box}
		<div class="box" role="presentation">
			{#each Object.entries(box) as [key, name] (key)}
				<button role="tab" aria-selected={view === key} class:active={view === key} onclick={() => onpick(key)}>{name}</button>
			{/each}
		</div>
	{/each}
</div>

<style>
	/* Smaller than the page's tabs, and boxed together, so it reads as a
	   switch inside the tab rather than more tabs. */
	.views { display: flex; flex-wrap: wrap; gap: 12px; margin-bottom: 16px; }
	.box {
		display: inline-flex;
		gap: 4px;
		padding: 4px;
		background: var(--deep);
		border-radius: 12px;
	}
	.views button {
		padding: 6px 18px;
		font: inherit;
		font-size: 0.95em;
		color: var(--muted);
		background: transparent;
		border: 0;
		border-radius: 9px;
		cursor: pointer;
	}
	.views button:hover { color: var(--text); }
	.views button.active { color: var(--text); background: var(--head); }
</style>
