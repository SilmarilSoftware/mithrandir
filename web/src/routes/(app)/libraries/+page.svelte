<script lang="ts">
	import LibraryList from '$lib/components/library/LibraryList.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<PageHeader title="Libraries" description="Pick a library to browse its films." />
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<LibraryList libraries={data.libraries} />
{/if}
