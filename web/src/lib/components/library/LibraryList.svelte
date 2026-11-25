<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '$lib/api/client';
	import type { components } from '$lib/api/schema';
	import EmptyState from '../shell/EmptyState.svelte';
	import Badge from '../ui/Badge.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';
	import SyncStatus from './SyncStatus.svelte';

	type Library = components['schemas']['Library'];
	type Sync = components['schemas']['ActiveSync'];
	type Job = components['schemas']['Job'];

	let { libraries, syncs }: { libraries: Library[]; syncs: Sync[] } = $props();

	// Local copies that the event stream keeps current; the props are the
	// first load.
	// svelte-ignore state_referenced_locally
	let libs = $state([...libraries]);
	// svelte-ignore state_referenced_locally
	let active = $state([...syncs]);

	async function reload() {
		const { data } = await api.GET('/api/v1/libraries');
		if (!data) return;
		libs = data.libraries ?? [];
		active = data.syncs ?? [];
	}

	// Progress of a known sync updates in place. Anything else about a sync,
	// such as one finishing or a new one starting, reloads the list. The
	// stream holds no history, so each (re)connect reloads too.
	function onJob(event: MessageEvent) {
		const job = JSON.parse(event.data) as Job;
		if (job.type !== 'plex.sync') return;
		const sync = active.find((s) => s.job.id === job.id);
		if (sync && (job.status === 'queued' || job.status === 'running')) sync.job = job;
		else void reload();
	}

	$effect(() => {
		const stream = new EventSource('/api/v1/events');
		stream.addEventListener('ready', () => void reload());
		stream.addEventListener('job', onJob);
		return () => stream.close();
	});

	const when = (t: string) => new Date(t).toLocaleString();
</script>

<div class="flex flex-col gap-4">
	{#each active as sync (sync.connectionId)}
		<SyncStatus job={sync.job} />
	{/each}

	{#if libs.length === 0}
		{#if active.length === 0}
			<EmptyState title="No libraries yet">
				<a href={resolve('/welcome')} class="underline">Finish setting up</a> to connect a Plex server
				and sync its movies.
			</EmptyState>
		{/if}
	{:else}
		<List label="Libraries">
			{#each libs as lib (lib.id)}
				<ListItem label={lib.title}>
					<a href={resolve(`/libraries/${lib.id}`)} class="truncate font-medium hover:underline">
						{lib.title}
					</a>
					<span class="text-sm text-muted-fg">{lib.serverName} · {lib.itemCount} movies</span>
					{#snippet actions()}
						{#if lib.syncState === 'syncing'}
							<Badge tone="accent">Syncing</Badge>
						{:else if lib.syncedAt}
							<span class="text-sm text-muted-fg">Synced {when(lib.syncedAt)}</span>
						{:else}
							<Badge>Not synced yet</Badge>
						{/if}
					{/snippet}
				</ListItem>
			{/each}
		</List>
	{/if}
</div>
