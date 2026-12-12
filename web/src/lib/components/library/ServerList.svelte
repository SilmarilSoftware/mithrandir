<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import EmptyState from '../shell/EmptyState.svelte';
	import Badge from '../ui/Badge.svelte';
	import Button from '../ui/Button.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';

	type Server = components['schemas']['Server'];

	let {
		servers,
		onconnect
	}: {
		servers: Server[];
		/** Called after a server connects, with the new connection's ID. */
		onconnect?: (server: Server, connectionId: string) => void;
	} = $props();

	// Per-server connect state, keyed by machine identifier.
	let connected = $state<Record<string, boolean>>({});
	let busy = $state<Record<string, boolean>>({});
	let failures = $state<Record<string, string>>({});

	async function connect(server: Server) {
		const id = server.machineIdentifier;
		busy[id] = true;
		failures[id] = '';
		const { data, error } = await api.POST('/api/v1/servers/{machineIdentifier}/connect', {
			params: { path: { machineIdentifier: id } }
		});
		busy[id] = false;
		if (data) {
			connected[id] = true;
			onconnect?.(server, data.id);
		} else failures[id] = problemDetail(error, 'Could not connect to this server.');
	}
</script>

{#if servers.length === 0}
	<EmptyState title="No Plex servers found">
		Servers you own or that are shared with your Plex account appear here.
	</EmptyState>
{:else}
	<List label="Servers">
		{#each servers as server (server.machineIdentifier)}
			{@const id = server.machineIdentifier}
			{@const isConnected = connected[id] || server.connectionId !== null}
			<ListItem label={server.name}>
				<span class="truncate font-medium">{server.name}</span>
				<span class="text-sm text-muted-fg">
					{server.role === 'owner' ? 'Owner' : 'Shared with you'}
				</span>
				{#if failures[id]}
					<p role="alert" class="text-sm text-danger">{failures[id]}</p>
				{/if}
				{#snippet actions()}
					{#if isConnected}<Badge tone="success">Connected</Badge>{/if}
					<Button
						variant={isConnected ? 'outline' : 'primary'}
						size="sm"
						disabled={busy[id]}
						onclick={() => connect(server)}
					>
						{isConnected ? 'Refresh' : 'Connect'}
					</Button>
				{/snippet}
			</ListItem>
		{/each}
	</List>
{/if}
