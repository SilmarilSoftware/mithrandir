<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import EmptyState from '../shell/EmptyState.svelte';
	import Badge from '../ui/Badge.svelte';
	import Button from '../ui/Button.svelte';
	import Dialog from '../ui/Dialog.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';
	import { toast } from '../ui/toast.svelte.ts';

	type Server = components['schemas']['Server'];

	let {
		servers,
		onconnect,
		ondisconnect
	}: {
		servers: Server[];
		/** Called after a server connects, with the new connection's ID. */
		onconnect?: (server: Server, connectionId: string) => void;
		/**
		 * With it, a connected server offers Disconnect, which asks once and
		 * then deletes everything Mithrandir keeps for it. Called after.
		 */
		ondisconnect?: (server: Server) => void | Promise<void>;
	} = $props();

	// Per-server state, keyed by machine identifier. connectionIds holds a
	// connection made or dropped here until the page loads the list again.
	let connectionIds = $state<Record<string, string | null>>({});
	let busy = $state<Record<string, boolean>>({});
	let failures = $state<Record<string, string>>({});
	let confirming = $state<Server>();
	let open = $state(false);

	function connectionOf(server: Server): string | null {
		const id = server.machineIdentifier;
		return id in connectionIds ? connectionIds[id] : server.connectionId;
	}

	// A server plex.tv no longer lists drops out once disconnected.
	const shown = $derived(servers.filter((s) => s.listed || connectionOf(s) !== null));

	async function connect(server: Server) {
		const id = server.machineIdentifier;
		busy[id] = true;
		failures[id] = '';
		const { data, error } = await api.POST('/api/v1/servers/{machineIdentifier}/connect', {
			params: { path: { machineIdentifier: id } }
		});
		busy[id] = false;
		if (data) {
			connectionIds[id] = data.id;
			onconnect?.(server, data.id);
		} else failures[id] = problemDetail(error, 'Could not connect to this server.');
	}

	function ask(server: Server) {
		confirming = server;
		open = true;
	}

	async function disconnect() {
		const server = confirming;
		const connectionId = server && connectionOf(server);
		open = false;
		if (!server || !connectionId) return;
		const id = server.machineIdentifier;
		busy[id] = true;
		failures[id] = '';
		const { response, error } = await api.DELETE('/api/v1/connections/{id}', {
			params: { path: { id: connectionId } }
		});
		busy[id] = false;
		// Gone already is what the person asked for.
		if (response.ok || response.status === 404) {
			connectionIds[id] = null;
			toast(`Disconnected “${server.name}”.`, 'success');
			await ondisconnect?.({ ...server, connectionId: null });
		} else failures[id] = problemDetail(error, 'Could not disconnect this server.');
	}
</script>

{#if shown.length === 0}
	<EmptyState title="No Plex servers found">
		Servers you own or that are shared with your Plex account appear here.
	</EmptyState>
{:else}
	<List label="Servers">
		{#each shown as server (server.machineIdentifier)}
			{const id = $derived(server.machineIdentifier)}
			{const isConnected = $derived(connectionOf(server) !== null)}
			<ListItem label={server.name}>
				<span class="truncate font-medium">{server.name}</span>
				<span class="text-sm text-muted-fg">
					{server.role === 'owner' ? 'Owner' : 'Shared with you'}{#if !server.listed}
						· No longer on your Plex account{/if}
				</span>
				{#if failures[id]}
					<p role="alert" class="text-sm text-danger">{failures[id]}</p>
				{/if}
				{#snippet actions()}
					{#if busy[id] && isConnected && confirming?.machineIdentifier === id}
						<span class="text-sm text-muted-fg" role="status">Disconnecting…</span>
					{:else if isConnected && server.listed}
						<Badge tone="success">Connected</Badge>
					{/if}
					{#if server.listed}
						<Button
							variant={isConnected ? 'outline' : 'primary'}
							size="sm"
							disabled={busy[id]}
							onclick={() => connect(server)}
						>
							{isConnected ? 'Refresh' : 'Connect'}
						</Button>
					{/if}
					{#if isConnected && ondisconnect}
						<Button
							variant="ghost"
							size="sm"
							class="text-danger"
							disabled={busy[id]}
							onclick={() => ask(server)}
						>
							Disconnect
						</Button>
					{/if}
				{/snippet}
			</ListItem>
		{/each}
	</List>
{/if}

<Dialog
	bind:open
	title={`Disconnect “${confirming?.name ?? ''}”?`}
	description="Mithrandir forgets this server and deletes what it keeps for it."
>
	<div class="flex flex-col gap-3 text-sm">
		<ul class="list-disc space-y-1 pl-5">
			<li>Its libraries, movies and shows in Mithrandir</li>
			<li>Proposals, chats and search indexes for those libraries</li>
			<li>The collections and playlists Mithrandir manages there, with their auto-add rules</li>
		</ul>
		<p class="text-muted-fg">
			Nothing changes in Plex: your movies, shows, collections and playlists stay as they are. Other
			people who use this server in Mithrandir keep theirs. You can connect it again later and it
			syncs from the start.
		</p>
	</div>
	{#snippet footer()}
		<Button variant="outline" onclick={() => (open = false)}>Cancel</Button>
		<Button variant="danger" onclick={disconnect}>Disconnect and delete</Button>
	{/snippet}
</Dialog>
