<script lang="ts">
	import { resolve } from '$app/paths';
	import LibraryList from '#lib/components/library/LibraryList.svelte';
	import CollectionGrid from '#lib/components/outputs/CollectionGrid.svelte';
	import OutputAdopt from '#lib/components/outputs/OutputAdopt.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';
	import { buttonVariants } from '#lib/components/ui/button.ts';
	import { collectionsHref } from '#lib/outputs/collections.ts';

	let { data } = $props();
</script>

<PageHeader
	title="Collections"
	description="Everything Mithrandir looks after in Plex, across all your libraries."
>
	{#snippet actions()}
		<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- builds on a resolved path -->
		<a href={collectionsHref(resolve('chat'), data.library)} class={buttonVariants()}>
			Ask for a new collection
		</a>
	{/snippet}
</PageHeader>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<div class="flex flex-col gap-10">
		<CollectionGrid outputs={data.outputs} libraries={data.libraries} library={data.library} />
		<OutputAdopt
			adoptable={data.adoptable}
			showLibrary={data.library === '' && data.libraries.length > 1}
		/>
		<section aria-labelledby="browse-heading" class="flex flex-col gap-3">
			<h2 id="browse-heading" class="text-lg font-semibold">Browse films</h2>
			<LibraryList libraries={data.libraries} />
		</section>
	</div>
{/if}
