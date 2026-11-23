<script lang="ts">
	import { api, problemDetail } from '$lib/api/client';
	import type { components } from '$lib/api/schema';

	type Server = components['schemas']['Server'];

	let { servers }: { servers: Server[] } = $props();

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
		if (data) connected[id] = true;
		else failures[id] = problemDetail(error, 'Could not connect to this server.');
	}
</script>

{#if servers.length === 0}
	<p class="text-neutral-600">
		No Plex servers were found for your account. Servers you own or that are shared with you appear
		here.
	</p>
{:else}
	<ul class="flex flex-col gap-3">
		{#each servers as server (server.machineIdentifier)}
			{@const id = server.machineIdentifier}
			{@const isConnected = connected[id] || server.connectionId !== null}
			<li
				aria-label={server.name}
				class="flex flex-wrap items-center gap-3 rounded border border-neutral-200 p-4"
			>
				<div class="flex min-w-0 flex-1 flex-col">
					<span class="truncate font-medium">{server.name}</span>
					<span class="text-sm text-neutral-600">
						{server.role === 'owner' ? 'Owner' : 'Shared with you'}
					</span>
				</div>
				{#if isConnected}
					<span class="rounded bg-green-100 px-2 py-1 text-sm text-green-800">Connected</span>
				{/if}
				<button
					type="button"
					class="rounded border border-neutral-300 px-3 py-1 text-sm hover:bg-neutral-100 disabled:opacity-60"
					disabled={busy[id]}
					onclick={() => connect(server)}
				>
					{isConnected ? 'Refresh' : 'Connect'}
				</button>
				{#if failures[id]}
					<p role="alert" class="w-full text-sm text-red-700">{failures[id]}</p>
				{/if}
			</li>
		{/each}
	</ul>
{/if}
