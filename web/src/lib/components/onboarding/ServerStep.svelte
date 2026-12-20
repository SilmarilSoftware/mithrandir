<script lang="ts">
	import type { SetupFlow } from '#lib/onboarding/flow.svelte.ts';
	import ServerList from '../library/ServerList.svelte';
	import ErrorState from '../shell/ErrorState.svelte';

	let { flow }: { flow: SetupFlow } = $props();
</script>

<p class="text-sm">
	Mithrandir reads your movies and shows from Plex. Connect the server that holds them. These are
	the servers your Plex account owns or that friends share with you.
</p>
{#if flow.serverFailure}
	<ErrorState message={flow.serverFailure} onretry={() => flow.loadServers()} />
{:else}
	<ServerList
		servers={flow.servers}
		onconnect={(server, connectionId) => flow.connected(server.machineIdentifier, connectionId)}
	/>
{/if}
<p class="text-sm text-muted-fg">You can connect more servers later on the Servers page.</p>
