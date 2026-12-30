<script>
	// A hardware ship's repo, for its reviewer: Fabricate's review checklist
	// (hackclub/halflife's lib/review-checklist.ts), the design files by kind,
	// and FART's viewer for its boards and models (backend/api/hardwarechecks.go).
	// The BOM, README and file rules follow the shipping guide
	// (src/content/docs/hardware/shipping-design.md) and the reviewers' canvas.
	//
	// The ticks are the reviewer's own notes to self, kept in this browser
	// only: they don't block a decision, and nobody else sees them.
	import { browser } from '$app/environment';

	let { hardware, submissionId, checks, repoUrl, demoUrl } = $props();

	const hwChecks = $derived((checks ?? []).filter((c) => c.id.startsWith('hw_')));
	const check = (id) => hwChecks.find((c) => c.id === id);
	const files = $derived(hardware?.files);
	const count = (kind) => files?.counts?.[kind] ?? 0;
	const hasPCB = $derived(count('pcb') + count('gerbers') > 0);
	const hasCAD = $derived(count('step') + count('cad') + count('meshes') > 0 || hardware?.onshape);

	// The steps, Fabricate's words for a design and a build together, since a
	// Crossroads ship is both. PCB, CAD and firmware only when the repo has
	// them; "found" is what the repo checks saw.
	const steps = $derived([
		{
			key: 'readme', label: 'README', found: hardware?.readme_images ? 'has pictures' : 'no pictures',
			ok: hardware?.readme_images,
			needs: ['What the project is, how it works and why they made it', 'A screenshot of the full assembly; with a PCB, the schematic and the board layout too', 'A section declaring any AI they used', 'It can\'t describe features that don\'t exist']
		},
		{
			key: 'bom', label: 'BOM', found: '', ok: null,
			needs: ['BOM.csv in the root of the repo', 'Written by hand, not exported from the PCB editor: only the parts they\'ll actually buy', 'Each part\'s name, its price in USD and a link to its product page (the PCB itself needs no link)', 'A line for the total']
		},
		...(hasPCB
			? [{
				key: 'pcb', label: 'PCB', found: `${count('pcb')} source, ${count('gerbers')} gerber`, ok: check('hw_pcb_source')?.status === 'pass',
				needs: ['KiCad: the .kicad_pro, .kicad_sch and .kicad_pcb', 'EasyEDA: the .json or .epro export, with both the schematic and the board', 'Gerbers in a .zip', 'Open it in FART: the board and schematic should be theirs, not a copied reference design']
			}]
			: []),
		...(hasCAD
			? [{
				key: 'cad', label: 'CAD', found: `${count('cad') + count('step')} source, ${count('meshes')} mesh`, ok: check('hw_cad_source')?.status === 'pass',
				needs: ['An editable source (Fusion, Onshape, FreeCAD, SolidWorks: .step, .f3d, .fcstd, .sldprt…), the whole thing assembled', 'Tinkercad, OpenSCAD, Blender and STL-only don\'t count as the source', 'Printable models (.stl, .3mf) are recommended alongside']
			}]
			: []),
		...(count('firmware')
			? [{
				key: 'firmware', label: 'Firmware', found: `${count('firmware')} file${count('firmware') === 1 ? '' : 's'}`, ok: true,
				needs: ['Source code (not only a compiled image) that does what the README says', 'Look inside zips too: firmware is sometimes only there']
			}]
			: []),
		{
			key: 'demo', label: 'Demo', found: demoUrl ? 'linked' : 'none', ok: !!demoUrl,
			needs: ['The real project, turned on and doing what it was built to do', 'It\'s the project in the README, not a different or borrowed one', 'Not built yet: the design itself is the demo, with renders and the files above']
		},
		{
			key: 'time', label: 'Time', found: '', ok: null,
			needs: ['Hackatime and the Lapse tab show the work behind the hours', 'Designing, soldering, assembly, testing and firmware count; waiting for parts doesn\'t', 'Timelapses point at the work, not the maker\'s face']
		}
	]);

	// Ticks, per ship, in this browser.
	const KEY = $derived(`crossroads.hw-checklist.${submissionId}`);
	let ticked = $state({});
	let loadedFor = null;
	$effect(() => {
		if (!browser || loadedFor === KEY) return;
		loadedFor = KEY;
		try {
			ticked = JSON.parse(localStorage.getItem(KEY) ?? '{}') ?? {};
		} catch {
			ticked = {};
		}
	});
	function tick(key, value) {
		ticked = { ...ticked, [key]: value };
		try {
			localStorage.setItem(KEY, JSON.stringify(ticked));
		} catch {
			// Private browsing: the ticks last as long as the page.
		}
	}
	const done = $derived(steps.filter((s) => ticked[s.key]).length);
	let openStep = $state(null);

	const KINDS = [['pcb', 'PCB & schematic'], ['gerbers', 'Gerbers'], ['step', 'STEP'], ['cad', 'CAD source'], ['meshes', 'Meshes'], ['firmware', 'Firmware']];
	const fileURL = (path) => (repoUrl && !path.endsWith('/') ? `${repoUrl.replace(/\/+$/, '')}/blob/HEAD/${path.split('/').map(encodeURIComponent).join('/')}` : null);
	const rest = (kind) => count(kind) - (files?.[kind]?.length ?? 0);
</script>

<div class="stack">
	<!-- Fabricate's checklist: what to look at before deciding. -->
	<section class="checklist" aria-labelledby="hw-checklist">
		<div class="row-between">
			<h3 id="hw-checklist">Checklist <span class="muted h-count">{done} of {steps.length}</span></h3>
			{#if hardware?.fart_url}
				<a class="btn small" href={hardware.fart_url} target="_blank" rel="noopener noreferrer" data-track="hw.fart">Open in FART</a>
			{/if}
		</div>
		<ol class="steps">
			{#each steps as s (s.key)}
				<li class:done={ticked[s.key]} class:open={openStep === s.key}>
					<label class="tick">
						<input type="checkbox" checked={!!ticked[s.key]} onchange={(e) => tick(s.key, e.currentTarget.checked)} data-track="hw.tick" />
						<span>{s.label}</span>
					</label>
					{#if s.found}<span class="found" class:warn={s.ok === false}>{s.found}</span>{/if}
					<button type="button" class="info" aria-expanded={openStep === s.key} aria-label="What to check: {s.label}" title="What to check"
						onclick={() => (openStep = openStep === s.key ? null : s.key)} data-track="hw.step">?</button>
				</li>
			{/each}
		</ol>
		{#if openStep}
			{@const s = steps.find((x) => x.key === openStep)}
			{#if s}
				<div class="needs small">
					<strong>{s.label}: what to check</strong>
					<ul>
						{#each s.needs as need (need)}<li>{need}</li>{/each}
					</ul>
				</div>
			{/if}
		{/if}
		<p class="small muted note">Ticks are notes for you, kept in this browser. FART shows the boards, schematics and 3D models, and runs KiCad's design rule checks.</p>
	</section>

	{#if !hardware}
		<p class="callout info small">The repo isn't on GitHub, or GitHub couldn't be asked, so there's no list of its files. Look through it by hand.</p>
	{:else}
		{#if hwChecks.some((c) => c.status !== 'pass')}
			<ul class="status small">
				{#each hwChecks.filter((c) => c.status !== 'pass') as c (c.id)}
					<li class={c.status}><span class="dot" aria-hidden="true"></span><span>{c.name}<span class="muted"> · {c.summary}</span></span></li>
				{/each}
			</ul>
		{/if}

		<section aria-labelledby="hw-files">
			<h3 id="hw-files">Design files <span class="muted h-count">{hardware.total} files in the repo</span></h3>
			<dl class="kinds">
				{#each KINDS as [kind, label] (kind)}
					<dt>{label}</dt>
					<dd>
						{#if files[kind]?.length}
							<ul class="files">
								{#each files[kind] as path (path)}
									<li>{#if fileURL(path)}<a href={fileURL(path)} target="_blank" rel="noopener noreferrer" data-track="hw.file">{path}</a>{:else}{path}{/if}</li>
								{/each}
								{#if rest(kind) > 0}<li class="muted">and {rest(kind)} more</li>{/if}
							</ul>
						{:else}<span class="muted">none</span>{/if}
					</dd>
				{/each}
				{#if hardware.onshape}
					<dt>Onshape</dt>
					<dd>Linked in the README</dd>
				{/if}
			</dl>
		</section>

	{/if}
</div>

<style>
	.note { margin: 6px 0 0; }
	h3 { margin: 0 0 6px; font-size: 20px; font-weight: 500; }
	.row-between { display: flex; justify-content: space-between; align-items: center; gap: 12px; flex-wrap: wrap; }
	.steps { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: 6px; }
	.steps > li { display: flex; align-items: center; gap: 8px; padding: 4px 6px 4px 10px; border-radius: 999px; background: var(--navy); border: 1px solid transparent; }
	.steps > li.open { border-color: var(--muted); }
	.steps > li.done .tick span { text-decoration: line-through; opacity: 0.7; }
	.tick { display: inline-flex; align-items: center; gap: 6px; font-weight: 500; cursor: pointer; }
	.found { font-size: 14px; color: var(--muted); }
	.found.warn { color: var(--danger); }
	.info { width: 22px; height: 22px; padding: 0; border-radius: 50%; border: 1px solid var(--muted); background: none; color: var(--muted); font: inherit; font-size: 13px; line-height: 1; cursor: pointer; }
	.needs { margin-top: 8px; padding: 8px 12px; border-radius: 10px; background: var(--navy); }
	.needs ul { margin: 4px 0 0; padding-left: 18px; color: var(--muted); }
	.status { list-style: none; padding: 0; margin: 0; display: flex; flex-direction: column; gap: 4px; }
	.status li { display: grid; grid-template-columns: auto minmax(0, 1fr); align-items: center; gap: 10px; }
	.dot { width: 9px; height: 9px; border-radius: 50%; background: var(--muted); }
	.status li.fail .dot { background: var(--danger); }
	.kinds { display: grid; grid-template-columns: max-content minmax(0, 1fr); gap: 4px 16px; margin: 0; }
	.kinds dt { color: var(--muted); }
	.kinds dd { margin: 0; min-width: 0; }
	.files { list-style: none; margin: 0; padding: 0; }
	.files li { overflow-wrap: anywhere; }
</style>
