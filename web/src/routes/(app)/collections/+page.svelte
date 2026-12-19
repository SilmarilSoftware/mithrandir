<script lang="ts">
	import CollectionGrid from '#lib/components/outputs/CollectionGrid.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

{#if data.failure}
	<PageHeader title="Collections" />
	<ErrorState message={data.failure} />
{:else}
	<CollectionGrid
		outputs={data.outputs}
		adoptable={data.adoptable}
		libraries={data.libraries}
		library={data.library}
		plexUnavailable={data.plexUnavailable}
	/>
{/if}
