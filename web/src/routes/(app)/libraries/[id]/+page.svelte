<script lang="ts">
	import { resolve } from '$app/paths';
	import Categorize from '$lib/components/library/Categorize.svelte';
	import IndexStatus from '$lib/components/library/IndexStatus.svelte';
	import ItemList from '$lib/components/library/ItemList.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';
	import { buttonVariants } from '$lib/components/ui/button';

	let { data } = $props();
</script>

<PageHeader title={data.title}>
	{#snippet actions()}
		<!-- The link builds on a resolved path. -->
		<!-- eslint-disable svelte/no-navigation-without-resolve -->
		<a
			href={`${resolve('/chat')}?library=${data.id}`}
			class={buttonVariants({ variant: 'outline' })}
		>
			Chat about {data.title}
		</a>
		<!-- eslint-enable svelte/no-navigation-without-resolve -->
	{/snippet}
</PageHeader>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<div class="flex flex-col gap-6">
		<IndexStatus libraryId={data.id} />
		<Categorize libraryId={data.id} />
		<ItemList libraryId={data.id} q={data.q} page={data.page} />
	</div>
{/if}
