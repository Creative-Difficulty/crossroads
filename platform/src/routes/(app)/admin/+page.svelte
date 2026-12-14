<script>
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import People from '#lib/admin/People.svelte';
	import Fulfilment from '#lib/admin/Fulfilment.svelte';
	import ShopItems from '#lib/admin/ShopItems.svelte';
	import StampTypes from '#lib/admin/StampTypes.svelte';
	import BoxTypes from '#lib/admin/BoxTypes.svelte';
	import Milestones from '#lib/admin/Milestones.svelte';
	import Stats from '#lib/admin/Stats.svelte';
	import ReviewSettings from '#lib/admin/ReviewSettings.svelte';
	import ReviewerStats from '#lib/admin/ReviewerStats.svelte';
	import ReviewerPay from '#lib/admin/ReviewerPay.svelte';
	import BlockedProjects from '#lib/admin/BlockedProjects.svelte';
	import AuditLog from '#lib/admin/AuditLog.svelte';
	import ProfileReports from '#lib/admin/ProfileReports.svelte';
	import Announce from '#lib/admin/Announce.svelte';
	import EventPollResponses from '#lib/admin/EventPollResponses.svelte';
	import { track } from '#lib/usage.js';
	import { isSuperadmin } from '#lib/session.svelte.js';

	const tabs = $derived({
		people: ['People', People],
		review: ['Review', ReviewSettings],
		reviewers: ['Review stats', ReviewerStats],
		blocked: ["Can't ship again", BlockedProjects],
		reports: ['Reported profiles', ProfileReports],
		stats: ['Stats', Stats],
		poll: ['Event poll', EventPollResponses],
		orders: ['Orders', Fulfilment],
		shop: ['Shop items', ShopItems],
		stamps: ['Special stamp types', StampTypes],
		boxes: ['Box types', BoxTypes],
		milestones: ['Milestones', Milestones],
		pay: ['Reviewer pay', ReviewerPay],
		// Only superadmins can use these; the backend checks too.
		...(isSuperadmin() ? { announce: ['Announce', Announce], audit: ['Audit log', AuditLog] } : {})
	});
	// ?tab=usage was its own tab before it joined Review stats.
	const wanted = $derived(page.url.searchParams.get('tab') === 'usage' ? 'reviewers' : page.url.searchParams.get('tab'));
	const tab = $derived(tabs[wanted] ? wanted : 'people');
	const Current = $derived(tabs[tab][1]);
	$effect(() => track('page', `admin.${tab}`, { page: 'admin' }));
</script>

<div class="page-head">
	<div class="stack-sm">
		<h1>Admin</h1>
		<p class="muted small">Setting up for launch: stamp types → box types and their drops → milestones → shop items (the rail pass costs 1,800). See planning/INTEGRATING.md.</p>
	</div>
</div>

<div class="tabs">
	{#each Object.entries(tabs) as [key, [label]]}
		<button class:active={tab === key} onclick={() => goto(`?tab=${key}`, { replace: true, reset: false })}>{label}</button>
	{/each}
</div>

{#key tab}<Current />{/key}
