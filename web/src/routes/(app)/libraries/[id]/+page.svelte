<script lang="ts">
	import { resolve } from '$app/paths';
	import ItemList from '$lib/components/library/ItemList.svelte';
	import BackLink from '$lib/components/shell/BackLink.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<BackLink href={resolve('/libraries')} label="Libraries" />
<PageHeader title={data.title} />
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<ItemList libraryId={data.id} q={data.q} page={data.page} />
{/if}
