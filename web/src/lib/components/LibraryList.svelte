<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '$lib/api/client';
	import type { components } from '$lib/api/schema';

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

{#each active as sync (sync.connectionId)}
	{@const job = sync.job}
	<div
		role="status"
		class="flex flex-col gap-1 rounded border border-blue-200 bg-blue-50 p-3 text-sm"
	>
		{#if job.status === 'queued'}
			<span>A library sync is waiting to start.</span>
		{:else if job.progressTotal > 0}
			<span>Syncing: {job.progressDone} of {job.progressTotal} movies</span>
			<progress max={job.progressTotal} value={job.progressDone} class="w-full"></progress>
		{:else}
			<span>Syncing…</span>
		{/if}
	</div>
{/each}

{#if libs.length === 0}
	{#if active.length === 0}
		<p class="text-neutral-600">
			No libraries yet. <a href={resolve('/servers')} class="underline">Connect a Plex server</a> to sync
			its movie libraries.
		</p>
	{/if}
{:else}
	<ul class="flex flex-col gap-3">
		{#each libs as lib (lib.id)}
			<li
				aria-label={lib.title}
				class="flex flex-wrap items-center gap-3 rounded border border-neutral-200 p-4"
			>
				<div class="flex min-w-0 flex-1 flex-col">
					<a href={resolve(`/libraries/${lib.id}`)} class="truncate font-medium hover:underline">
						{lib.title}
					</a>
					<span class="text-sm text-neutral-600">{lib.serverName} · {lib.itemCount} movies</span>
				</div>
				<span class="text-sm text-neutral-600">
					{#if lib.syncState === 'syncing'}
						Syncing
					{:else if lib.syncedAt}
						Synced {when(lib.syncedAt)}
					{:else}
						Not synced yet
					{/if}
				</span>
			</li>
		{/each}
	</ul>
{/if}
