<script>
	// A project's Lapse timelapses, on its maker's page: the ones reviewers
	// find on its Hackatime projects, and the ones linked here. Hardware has no
	// editor plugin, so Lapse is how its time gets into Hackatime with
	// something to show for it. leftover: the project tracks its time another
	// way now, so only the ones linked here show, to unlink.
	import { onMount } from 'svelte';
	import { api } from '#lib/api.js';
	import { hours, date } from '#lib/format.js';

	let { project, locked = false, leftover = false } = $props();
	const path = $derived(`/projects/${project.id}/timelapses`);

	let report = $state(null);
	const shown = $derived((report?.timelapses ?? []).filter((t) => t.linked || !leftover));
	let loadError = $state('');
	let link = $state('');
	let busy = $state(false);
	let error = $state('');

	async function load() {
		loadError = '';
		try {
			report = await api('GET', path);
		} catch (e) {
			loadError = e.message;
		}
	}
	onMount(load);

	async function add(e) {
		e.preventDefault();
		if (!link.trim()) return;
		busy = true;
		error = '';
		try {
			await api('POST', path, { link: link.trim() });
			link = '';
			await load();
		} catch (err) {
			error = err.message;
		} finally {
			busy = false;
		}
	}

	async function unlink(t) {
		busy = true;
		error = '';
		try {
			await api('DELETE', `${path}/${encodeURIComponent(t.id)}`);
			await load();
		} catch (err) {
			error = err.message;
		} finally {
			busy = false;
		}
	}
</script>

{#if !leftover || shown.length}
<section class="panel" aria-labelledby="lapse-head">
	<div class="panel-head" id="lapse-head">Lapse timelapses</div>
	<div class="panel-body compact">
		{#if leftover}<span class="small muted">This project doesn't track its time with Lapse / Hackatime. Unlink a timelapse to link it to another project.</span>
		{:else}<span class="small muted">
			Record your work with <a href="https://lapse.hackclub.com" target="_blank" rel="noreferrer">Lapse</a> and publish each timelapse onto
			{project.hackatime_projects.length ? `your Hackatime project (${project.hackatime_projects.join(', ')})` : 'this project’s Hackatime project'}:
			its time then counts in Hackatime{project.hardware ? ', and reviewers can watch how you built it' : ''}.
			Public ones show up here on their own. Unlisted ones only show once you link them below.
		</span>{/if}
		{#if loadError}<p class="callout warn small">{loadError}</p>{/if}
		{#if report?.error}<p class="callout warn small">{report.error}</p>{/if}
		{#if shown.length}
			<ul class="lapses">
				{#each shown as t (t.id)}
					<li>
						{#if t.thumbnail_url}<img src={t.thumbnail_url} alt="" loading="lazy" />{:else}<span class="thumb" aria-hidden="true"></span>{/if}
						<span class="what">
							<a href={t.url} target="_blank" rel="noreferrer">{t.name || 'Untitled'}</a>
							<span class="small muted">
								{date(t.created_at)} · {hours(t.seconds)}{t.hackatime_project ? ` · on ${t.hackatime_project}` : ''}{t.visibility === 'UNLISTED' ? ' · unlisted' : ''}{!t.playback_url ? ' · still rendering' : ''}
							</span>
						</span>
						{#if t.linked && !locked}<button class="link-btn small muted" disabled={busy} onclick={() => unlink(t)}>Unlink</button>{/if}
					</li>
				{/each}
			</ul>
		{:else if report}
			<p class="small muted">No timelapses yet.</p>
		{/if}
		{#if report?.missing?.length}<p class="small muted">Lapse doesn't have some linked ones any more: {report.missing.join(', ')}</p>{/if}
		{#if !leftover}<form class="row add" onsubmit={add}>
			<input type="url" inputmode="url" placeholder="https://lapse.hackclub.com/timelapse/…" aria-label="Timelapse link" bind:value={link} disabled={busy} />
			<button class="btn" disabled={busy || !link.trim()}>{busy ? 'Linking…' : 'Link'}</button>
		</form>{/if}
		{#if error}<p class="callout warn small" role="alert">{error}</p>{/if}
	</div>
</section>
{/if}

<style>
	.lapses { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: 8px; }
	.lapses li { display: grid; grid-template-columns: 80px minmax(0, 1fr) auto; gap: 12px; align-items: center; }
	.lapses img, .thumb { width: 80px; height: 45px; object-fit: cover; border-radius: 6px; background: var(--navy); }
	.what { display: flex; flex-direction: column; min-width: 0; }
	.what a { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.add { gap: 8px; flex-wrap: nowrap; }
	.add input { flex: 1; min-width: 0; }
</style>
