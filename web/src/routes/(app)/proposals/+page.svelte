<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import ProposalQueue from '$lib/components/proposals/ProposalQueue.svelte';
	import EmptyState from '$lib/components/shell/EmptyState.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';

	let { data } = $props();

	function pick(event: Event) {
		const id = (event.currentTarget as HTMLSelectElement).value;
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- builds on a resolved path
		void goto(`${resolve('/proposals')}?library=${encodeURIComponent(id)}`);
	}
</script>

<PageHeader title="Review" description="Proposals waiting for your decision, by library.">
	{#snippet actions()}
		{#if data.libraries.length > 1}
			<select
				aria-label="Library"
				class="h-9 rounded-md border bg-surface px-3 text-sm"
				value={data.libraryId}
				onchange={pick}
			>
				{#each data.libraries as lib (lib.id)}
					<option value={lib.id}>{lib.title} · {lib.serverName}</option>
				{/each}
			</select>
		{/if}
	{/snippet}
</PageHeader>

{#if data.failure}
	<ErrorState message={data.failure} />
{:else if !data.libraryId}
	<EmptyState title="No libraries yet">
		<a href={resolve('/servers')} class="underline">Connect a Plex server</a> and sync a library first.
	</EmptyState>
{:else}
	{#key data.libraryId}
		<ProposalQueue libraryId={data.libraryId} initial={data.state} />
	{/key}
{/if}
