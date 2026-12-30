<script>
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import People from '#lib/admin/People.svelte';
	import Orders from '#lib/admin/Orders.svelte';
	import Grants from '#lib/admin/Grants.svelte';
	import ShopItems from '#lib/admin/ShopItems.svelte';
	import StampTypes from '#lib/admin/StampTypes.svelte';
	import BoxTypes from '#lib/admin/BoxTypes.svelte';
	import Milestones from '#lib/admin/Milestones.svelte';
	import Views from '#lib/admin/Views.svelte';
	import Stats from '#lib/admin/Stats.svelte';
	import ReviewSettings from '#lib/admin/ReviewSettings.svelte';
	import ReviewerStats from '#lib/admin/ReviewerStats.svelte';
	import ReviewerPay from '#lib/admin/ReviewerPay.svelte';
	import AuditLog from '#lib/admin/AuditLog.svelte';
	import ProfileReports from '#lib/admin/ProfileReports.svelte';
	import Announce from '#lib/admin/Announce.svelte';
	import { track } from '#lib/usage.js';
	import { isSuperadmin } from '#lib/session.svelte.js';

	// Each tab is a label and what it shows: one component, or several views
	// with a switch between them. ?tab= names the view, or the tab if it has
	// only one. apart starts a new box in the switch. A view's key is also its name in the usage stats, so keep it.
	const tabs = $derived([
		['Stats', { stats: ['Stats', Stats] }],
		[
			'Review',
			{
				review: ['Review settings', ReviewSettings],
				reviewers: ['Review stats', ReviewerStats],
				pay: ['Reviewer pay', ReviewerPay]
			}
		],
		[
			'Shop',
			{
				orders: ['Shop orders', Orders],
				// Grants go out through HCB and have their own queue.
				grants: ['Grants', Grants],
				shop: ['Shop items', ShopItems, { apart: true }]
			}
		],
		['People', { people: ['People', People] }],
		[
			'Stamps and boxes',
			{
				stamps: ['Special stamp types', StampTypes],
				boxes: ['Box types', BoxTypes],
				milestones: ['Milestones', Milestones]
			}
		],
		['Reported profiles', { reports: ['Reported profiles', ProfileReports] }],
		// Only superadmins can use these; the backend checks too.
		...(isSuperadmin() ? [['Announce', { announce: ['Announce', Announce] }], ['Audit log', { audit: ['Audit log', AuditLog] }]] : [])
	]);
	// Older links: ?tab=usage was its own tab before it joined Review stats, and
	// grants were ?tab=orders&view=grants (connecting HCB still comes back there).
	const wanted = $derived.by(() => {
		const tab = page.url.searchParams.get('tab');
		if (tab === 'usage') return 'reviewers';
		if (tab === 'orders' && page.url.searchParams.get('view') === 'grants') return 'grants';
		return tab;
	});
	const open = $derived(tabs.find(([, views]) => Object.hasOwn(views, wanted)) ?? tabs[0]);
	const views = $derived(open[1]);
	const view = $derived(Object.hasOwn(views, wanted) ? wanted : Object.keys(views)[0]);
	// The switch's boxes, each { key: label }.
	const boxes = $derived.by(() => {
		const out = [{}];
		for (const [key, [label, , opts]] of Object.entries(views)) {
			if (opts?.apart) out.push({});
			out.at(-1)[key] = label;
		}
		return out;
	});
	const Current = $derived(views[view][1]);
	$effect(() => track('page', `admin.${view}`, { page: 'admin' }));

	const show = (key) => goto(`?tab=${key}`, { replace: true, reset: false });
</script>

<div class="page-head">
	<div class="stack-sm">
		<h1>Admin</h1>
		<p class="muted small">Setting up for launch: stamp types → box types and their drops → milestones → shop items (the rail pass costs 1,800). See planning/INTEGRATING.md.</p>
	</div>
</div>

<div class="tabs">
	{#each tabs as tab (tab[0])}
		<button class:active={open[0] === tab[0]} onclick={() => show(Object.keys(tab[1])[0])}>{tab[0]}</button>
	{/each}
</div>

{#if Object.keys(views).length > 1}
	<Views {boxes} {view} label={open[0]} onpick={show} />
{/if}

{#key view}<Current />{/key}
