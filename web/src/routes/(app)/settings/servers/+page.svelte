<script lang="ts">
	import ServerList from '$lib/components/library/ServerList.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="Plex servers"
	description="Connect a Plex server to use its libraries in Mithrandir."
/>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<ServerList servers={data.servers} />
{/if}
