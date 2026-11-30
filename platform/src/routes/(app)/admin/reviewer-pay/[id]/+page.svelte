<script>
	// Admin → Reviewer pay → a reviewer: their Compensation tab exactly as
	// they see it, for superadmins (GET /superadmin/reviewer-pay/reviewers/{id}/compensation).
	// Read only: nothing here changes how they're paid.
	import { page } from '$app/state';
	import Compensation from '#lib/review/Compensation.svelte';

	const id = $derived(page.params.id);
	let name = $state('');
</script>

<svelte:head><title>{name ? `${name}'s pay` : 'Reviewer pay'} · Crossroads</title></svelte:head>

<div class="page-head">
	<div class="stack-sm">
		<h1>{name ? `${name}'s Compensation tab` : 'Compensation tab'}</h1>
		<p class="muted">What they see on their Compensation tab, as they see it. It's read only: nothing here changes how they're paid.</p>
	</div>
	<div class="row">
		<a class="btn small ghost" href="/admin?tab=pay">Back to Reviewer pay</a>
	</div>
</div>

{#key id}
	<Compensation userId={id} onload={(d) => (name = d.name)} />
{/key}
