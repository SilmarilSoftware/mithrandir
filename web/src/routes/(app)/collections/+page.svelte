<script lang="ts">
	import LibraryList from '#lib/components/library/LibraryList.svelte';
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
	/>
	<section aria-labelledby="browse-heading" class="mt-10 flex flex-col gap-3">
		<h2 id="browse-heading" class="scroll-mt-20 text-lg font-semibold">Browse films</h2>
		<LibraryList libraries={data.libraries} />
	</section>
{/if}
