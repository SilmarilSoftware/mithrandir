<script lang="ts">
	import type { SetupFlow } from '$lib/onboarding/flow.svelte';
	import SyncStatus from '../library/SyncStatus.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import Badge from '../ui/Badge.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';

	let { flow }: { flow: SetupFlow } = $props();

	let retryFailure = $state('');
	async function retry() {
		retryFailure = await flow.retrySync();
	}

	const failure = $derived(retryFailure || flow.syncFailure);
	const connected = $derived(flow.done('server'));
</script>

<p class="text-sm">
	Mithrandir copies the details of every movie library on your server: titles, cast, genres and the
	collections you already have. It only reads; nothing changes in Plex.
</p>

{#if failure}
	<ErrorState message={failure} onretry={retry} />
{/if}

{#each flow.syncs as sync (sync.connectionId)}
	<SyncStatus job={sync.job} />
{/each}

{#if !connected}
	<p class="text-sm text-muted-fg">Connect a server first, and its movies sync here.</p>
{:else if flow.libraries.length > 0}
	<List label="Synced libraries">
		{#each flow.libraries as lib (lib.id)}
			<ListItem label={lib.title}>
				<span class="truncate font-medium">{lib.title}</span>
				<span class="text-sm text-muted-fg">{lib.serverName} · {lib.itemCount} movies</span>
				{#snippet actions()}
					{#if lib.syncState === 'syncing'}
						<Badge tone="accent">Syncing</Badge>
					{:else if lib.syncedAt}
						<Badge tone="success">Synced</Badge>
					{:else}
						<Badge>Waiting</Badge>
					{/if}
				{/snippet}
			</ListItem>
		{/each}
	</List>
{:else if flow.syncs.length === 0 && !failure}
	<p class="text-sm text-muted-fg">
		Your server has no movie libraries. Mithrandir works with movie libraries for now; add one in
		Plex, or connect another server.
	</p>
{/if}
