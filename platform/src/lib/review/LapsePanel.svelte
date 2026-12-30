<script>
	// A ship's Lapse timelapses: the public ones on its Hackatime projects,
	// and the ones its maker linked (unlisted ones too). Their time is already
	// in Hackatime when they were published onto a Hackatime project, so it's
	// evidence for the hours, never extra hours. Time that wasn't real work
	// can be cut while watching (cuts, oncuts: see LapsePlayer); null cuts
	// for those who can't decide the ship. Cuts are the reviewer's own, for
	// the stage they're at; cutBefore is what earlier stages wrote about
	// theirs, which is already off the hours.
	import { hours, date, clock, cutSeconds } from '#lib/format.js';
	import LapsePlayer from './LapsePlayer.svelte';

	let { lapse, submission, checks, hardware, cuts = null, oncuts, cutBefore = [] } = $props();
	const cutOf = (id) => (cuts ?? []).filter((c) => c.lapse_id === id).reduce((n, c) => n + cutSeconds(c), 0);
	const cutTotal = $derived((cuts ?? []).reduce((n, c) => n + cutSeconds(c), 0));
	const lapseChecks = $derived((checks ?? []).filter((c) => c.id.startsWith('lapse_')));
	const current = $derived((lapse?.timelapses ?? []).filter((t) => !t.earlier));
	const earlier = $derived((lapse?.timelapses ?? []).filter((t) => t.earlier));
	// What fullscreen can move between, in the order they're listed.
	const all = $derived([...current, ...earlier]);
	const coverage = $derived(submission.new_seconds > 0 ? Math.min(1, (lapse?.seconds ?? 0) / submission.new_seconds) : 0);
	let open = $state(null);
	$effect(() => {
		// Open the first one, once.
		if (open === null && current.length) open = current[0].id;
	});
</script>

{#if lapse?.error}<p class="callout warn small">{lapse.error}</p>{/if}
{#if lapse?.missing?.length}
	<p class="callout warn small">Linked, but Lapse doesn't have them any more (deleted or taken down): {lapse.missing.join(', ')}</p>
{/if}
<div class="stack">
	<div class="tiles">
		<div class="tile"><span class="label">Recorded this ship</span><strong>{hours(lapse?.seconds ?? 0)}</strong></div>
		<div class="tile"><span class="label">Claimed by this ship</span><strong>{hours(submission.new_seconds)}</strong></div>
		<div class="tile"><span class="label">Covered by video</span><strong>{Math.round(coverage * 100)}%</strong></div>
		<div class="tile"><span class="label">Timelapses</span><strong>{current.length}</strong></div>
		{#if cuts !== null}<div class="tile" class:cut={cutTotal > 0}><span class="label">Cut while watching</span><strong>{cutTotal ? clock(cutTotal) : 'none'}</strong></div>{/if}
	</div>
	{#if lapseChecks.length}
		<ul class="status small">
			{#each lapseChecks as c (c.id)}
				<li class={c.status}><span class="dot" aria-hidden="true"></span><span>{c.name}{#if c.summary && c.status !== 'pass'}<span class="muted"> · {c.summary}</span>{/if}</span><span class="muted">{c.status === 'pass' ? 'yes' : c.status === 'fail' ? 'no' : "couldn't check"}</span></li>
			{/each}
		</ul>
	{/if}
	<p class="small muted">
		Lapse sends a timelapse's time to Hackatime when it's published onto a Hackatime project, so it's already in the hours: watch to see the work was real, not to add time.
		{#if lapse?.lists_unlisted}
			Public and unlisted timelapses on the ship's Hackatime projects show here, and any the maker linked.
		{:else}
			Lapse only lists public timelapses on Hackatime projects; unlisted ones show here when the maker links them.
		{/if}
		{#if cuts !== null && current.length}
			Time in them that wasn't real work (idle, a tutorial, another project) can be cut as you watch: it comes off the hours, and goes into why they were deflated.
		{/if}
	</p>

	{#each cutBefore as c (c.id)}
		<p class="callout info small">Already cut{c.name ? ` by ${c.name}` : ''}, and off the hours you start from, so don't cut it again: {c.text}</p>
	{/each}

	{#if !lapse}
		<p class="muted">No Lapse data.</p>
	{:else if !current.length && !earlier.length}
		<p class="muted">{hardware ? 'No timelapses. Hardware time without timelapses is worth asking about: how was it tracked?' : 'No timelapses on this ship.'}</p>
	{/if}

	{#each [['This ship', current], ['Earlier ships', earlier]] as [heading, list] (heading)}
		{#if list.length}
			<section class="stack-sm">
				{#if earlier.length}<h3 class="small">{heading}</h3>{/if}
				<ul class="lapses">
					{#each list as t (t.id)}
						<li class:open={open === t.id}>
							<button type="button" class="head" aria-expanded={open === t.id} onclick={() => (open = open === t.id ? '' : t.id)}>
								{#if t.thumbnail_url}<img src={t.thumbnail_url} alt="" loading="lazy" />{:else}<span class="thumb" aria-hidden="true"></span>{/if}
								<span class="what">
									<strong>{t.name || 'Untitled'}</strong>
									<span class="small muted">
										{date(t.created_at)} · {hours(t.seconds)} tracked
										{#if t.hackatime_project} · on {t.hackatime_project}{/if}
										{#if t.linked} · linked{/if}
										{#if t.visibility === 'UNLISTED'} · unlisted{/if}
									</span>
								</span>
								<span class="flags">
									{#if cutOf(t.id)}<span class="tag">{clock(cutOf(t.id))} cut</span>{/if}
									{#if t.blocker}<span class="tag">Withheld</span>{/if}
									{#if !t.owner_matches}<span class="tag">Not theirs: {t.owner_handle}</span>{/if}
								</span>
							</button>
							{#if open === t.id}
								<div class="body">
									<LapsePlayer timelapse={t} tracked list={all} onpick={(id) => (open = id)} {cuts} {oncuts} />
									<a class="small" href={t.url} target="_blank" rel="noreferrer" data-track="lapse.open">Open on Lapse</a>
								</div>
							{/if}
						</li>
					{/each}
				</ul>
			</section>
		{/if}
	{/each}
</div>

<style>
	.tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(110px, 1fr)); gap: 8px; }
	.tile { display: flex; flex-direction: column; padding: 6px 12px; border-radius: 10px; background: var(--navy); }
	.tile .label { font-size: 15px; color: var(--muted); }
	.tile.cut strong { color: var(--danger); }
	.tile strong { font-size: 22px; font-weight: 400; font-variant-numeric: tabular-nums; }
	.status, .lapses { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: 4px; }
	.status li { display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 10px; }
	.dot { width: 9px; height: 9px; border-radius: 50%; background: var(--muted); }
	.status li.pass .dot { background: var(--good); }
	.status li.fail .dot { background: var(--danger); }
	.tag { padding: 0 8px; border-radius: 999px; font-size: 13px; background: var(--danger); color: var(--rv-on-danger); white-space: nowrap; }
	.lapses { gap: 8px; }
	.lapses li { border-radius: 10px; background: var(--navy); overflow: hidden; }
	.head { display: grid; grid-template-columns: 96px minmax(0, 1fr) auto; gap: 12px; align-items: center; width: 100%; padding: 8px; border: 0; background: transparent; color: inherit; font: inherit; text-align: left; cursor: pointer; }
	.head img, .thumb { width: 96px; height: 54px; object-fit: cover; border-radius: 6px; background: var(--rv-sunk, rgb(0 0 0 / 0.3)); }
	.what { display: flex; flex-direction: column; min-width: 0; }
	.what strong { font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.flags { display: flex; gap: 6px; flex-wrap: wrap; justify-content: end; }
	.body { padding: 0 8px 10px; display: flex; flex-direction: column; gap: 6px; }
</style>
