<script lang="ts">
	import { refreshAll } from '$app/navigation';
	import PlexWebhook from '#lib/components/library/PlexWebhook.svelte';
	import ServerList from '#lib/components/library/ServerList.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="Plex servers"
	description="Connect a Plex server to use its libraries in Mithrandir."
/>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<ServerList servers={data.servers} ondisconnect={() => refreshAll()} />
{/if}
{#if data.webhook}
	<div class="mt-6"><PlexWebhook webhook={data.webhook} /></div>
{/if}
