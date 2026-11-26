<script lang="ts">
	import ItemList from '$lib/components/library/ItemList.svelte';
	import LibraryStatus from '$lib/components/library/LibraryStatus.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';

	let { data } = $props();

	const description = $derived(
		data.library
			? [
					`${data.library.itemCount} ${data.library.itemCount === 1 ? 'film' : 'films'}`,
					data.library.serverName
				]
					.filter(Boolean)
					.join(' · ')
			: undefined
	);
</script>

<PageHeader title={data.title} {description} />
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<div class="flex flex-col gap-8">
		<ItemList libraryId={data.id} query={data.query} page={data.page} />
		<LibraryStatus libraryId={data.id} syncedAt={data.library?.syncedAt} />
	</div>
{/if}
