<script lang="ts">
	import { resolve } from '$app/paths';
	import ItemFacts from '$lib/components/library/ItemFacts.svelte';
	import BackLink from '$lib/components/shell/BackLink.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<BackLink href={resolve(`/libraries/${data.libraryId}`)} label="Back to the library" />
{#if data.item}
	<PageHeader title={data.item.year ? `${data.item.title} (${data.item.year})` : data.item.title} />
	<ItemFacts item={data.item} />
{:else}
	<ErrorState message={data.failure} />
{/if}
