<script lang="ts">
	import { resolve } from '$app/paths';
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

<PageHeader title={data.title} {description}>
	{#snippet actions()}
		<a
			href={resolve(`/libraries/${data.id}/outputs`)}
			class="inline-flex h-9 items-center rounded-md border bg-surface px-3 text-sm font-medium hover:bg-raised"
		>
			Collections and playlists
		</a>
	{/snippet}
</PageHeader>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<div class="flex flex-col gap-8">
		<ItemList libraryId={data.id} query={data.query} page={data.page} />
		<LibraryStatus libraryId={data.id} syncedAt={data.library?.syncedAt} />
	</div>
{/if}
