<script lang="ts">
	import { resolve } from '$app/paths';
	import ProposalView from '$lib/components/proposals/ProposalView.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';

	let { data } = $props();
</script>

<!-- The link builds on a resolved path. -->
<!-- eslint-disable svelte/no-navigation-without-resolve -->
<a
	href={`${resolve('/proposals')}?library=${data.proposal?.libraryId ?? ''}`}
	class="mb-4 inline-block text-sm text-muted-fg hover:underline"
>
	← Review
</a>
<!-- eslint-enable svelte/no-navigation-without-resolve -->
{#if data.proposal}
	{#key data.proposal.id}
		<ProposalView proposal={data.proposal} />
	{/key}
{:else}
	<ErrorState message={data.failure} />
{/if}
