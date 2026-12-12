<script lang="ts">
	import { getContext } from 'svelte';
	import { resolve } from '$app/paths';
	import ProposalView from '#lib/components/proposals/ProposalView.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import type { ProposalDetail } from '#lib/proposals/states.ts';

	let { data } = $props();
	const changed = getContext<((p: ProposalDetail) => void) | undefined>('review:changed');
	const deleted = getContext<((id: string) => void) | undefined>('review:deleted');
</script>

<!-- On a phone the queue is hidden here, so this leads back to it. -->
<a
	href={resolve('review')}
	class="mb-4 inline-block text-sm text-muted-fg hover:underline lg:hidden"
>
	← Review
</a>
{#if data.proposal}
	{#key data.proposal.id}
		<ProposalView proposal={data.proposal} onchange={changed} ondelete={deleted} />
	{/key}
{:else}
	<ErrorState message={data.failure} />
{/if}
