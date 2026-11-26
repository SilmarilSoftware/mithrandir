<script lang="ts">
	import { resolve } from '$app/paths';
	import Categorize from '$lib/components/library/Categorize.svelte';
	import IndexStatus from '$lib/components/library/IndexStatus.svelte';
	import ItemList from '$lib/components/library/ItemList.svelte';
	import BackLink from '$lib/components/shell/BackLink.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';
	import { buttonVariants } from '$lib/components/ui/button';

	let { data } = $props();
</script>

<BackLink href={resolve('/libraries')} label="Libraries" />
<PageHeader title={data.title}>
	{#snippet actions()}
		<a href={resolve(`/libraries/${data.id}/chat`)} class={buttonVariants({ variant: 'outline' })}>
			Chat
		</a>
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
