<script lang="ts">
	import { resolve } from '$app/paths';
	import OutputAdopt from '$lib/components/outputs/OutputAdopt.svelte';
	import OutputList from '$lib/components/outputs/OutputList.svelte';
	import BackLink from '$lib/components/shell/BackLink.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<BackLink href={resolve(`/libraries/${data.id}`)} label={data.libraryTitle} />
<PageHeader
	title="Your collections and playlists"
	description={`What Mithrandir manages in Plex in ${data.libraryTitle}`}
/>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<OutputList outputs={data.outputs} />
	<OutputAdopt libraryId={data.id} adoptable={data.adoptable} />
{/if}
