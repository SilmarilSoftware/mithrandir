<script lang="ts">
	import { resolve } from '$app/paths';
	import ItemList from '#lib/components/library/ItemList.svelte';
	import LibraryStatus from '#lib/components/library/LibraryStatus.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';
	import { countOf } from '#lib/library/nouns.ts';
	import { collectionsHref } from '#lib/outputs/collections.ts';

	let { data } = $props();

	const mediaType = $derived(data.library?.mediaType ?? 'movie');
	const description = $derived(
		data.library
			? [countOf(data.library.itemCount, mediaType), data.library.serverName]
					.filter(Boolean)
					.join(' · ')
			: undefined
	);
</script>

<PageHeader title={data.title} {description}>
	{#snippet actions()}
		<!-- eslint-disable svelte/no-navigation-without-resolve -- builds on a resolved path -->
		<a
			href={collectionsHref(resolve('collections'), data.id)}
			class="inline-flex h-9 items-center rounded-md border bg-surface px-3 text-sm font-medium hover:bg-raised"
		>
			Collections and playlists
		</a>
		<!-- eslint-enable svelte/no-navigation-without-resolve -->
	{/snippet}
</PageHeader>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<div class="flex flex-col gap-8">
		<ItemList libraryId={data.id} {mediaType} query={data.query} page={data.page} />
		<LibraryStatus libraryId={data.id} {mediaType} syncedAt={data.library?.syncedAt} />
	</div>
{/if}
