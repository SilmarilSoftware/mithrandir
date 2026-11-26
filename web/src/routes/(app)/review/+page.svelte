<script lang="ts">
	import { resolve } from '$app/paths';
	import ProposalQueue from '$lib/components/proposals/ProposalQueue.svelte';
	import EmptyState from '$lib/components/shell/EmptyState.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';
	import { nav } from '$lib/shell/nav.svelte';

	let { data } = $props();

	// The top bar's switcher picks the library whose queue this is.
	const libraryId = $derived(nav.libraryId || data.libraryId);
</script>

<PageHeader title="Review" description="Proposals waiting for your decision, by library." />

{#if data.failure}
	<ErrorState message={data.failure} />
{:else if !libraryId}
	<EmptyState title="No libraries yet">
		<a href={resolve('/settings/servers')} class="underline">Connect a Plex server</a> and sync a library
		first.
	</EmptyState>
{:else}
	{#key libraryId}
		<ProposalQueue {libraryId} initial={data.state} />
	{/key}
{/if}
