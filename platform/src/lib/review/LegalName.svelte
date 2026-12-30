<script>
	// A maker's legal name from Hack Club Auth (legalName in review.js), the
	// one the Unified YSWS DB gets, or a warning when there's none on file.
	import { legalName } from '#lib/review.js';

	let { first, last } = $props();
	const name = $derived(legalName(first, last));
</script>

{#if name}{name}{:else}<span class="badge warn" title="Hack Club Auth has no name for them, so the Unified YSWS DB would get none">No name on file</span>{/if}
