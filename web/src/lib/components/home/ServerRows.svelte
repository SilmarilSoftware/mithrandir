<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import { jobLine, serverLine, type ServerGroup } from '#lib/home/home.ts';
	import ErrorState from '../shell/ErrorState.svelte';
	import Progress from '../ui/Progress.svelte';
	import LibraryRow from './LibraryRow.svelte';

	// One Plex server in Home's library table: its name, when it last synced
	// and Sync now, one bar for a sync of all its libraries, then a row per
	// library that is on.
	let {
		group,
		names,
		admin,
		now,
		onchanged
	}: {
		group: ServerGroup;
		/** Each library's name, with its server when there are several. */
		names: Map<string, string>;
		admin: boolean;
		now: () => Date;
		onchanged: () => void;
	} = $props();

	let busy = $state(false);
	let failure = $state('');

	async function sync() {
		[busy, failure] = [true, ''];
		const { error, response } = await api.POST('/api/v1/connections/{id}/sync', {
			params: { path: { id: group.connectionId } }
		});
		busy = false;
		if (!response.ok) failure = problemDetail(error, 'Could not start a sync.');
		onchanged();
	}
</script>

<section aria-label={group.name} class="flex flex-col">
	<div class="flex flex-wrap items-center gap-x-3 gap-y-1 border-b bg-bg px-4 py-2 md:px-5">
		<svg
			aria-hidden="true"
			class="size-4 shrink-0"
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="2"
			stroke-linecap="round"
			stroke-linejoin="round"
		>
			<rect x="3" y="4" width="18" height="7" rx="2" />
			<rect x="3" y="13" width="18" height="7" rx="2" />
			<path d="M7 7.5h.01M7 16.5h.01" />
		</svg>
		<h3 class="text-sm font-semibold">{group.name}</h3>
		<span class="min-w-0 flex-1 truncate text-sm text-muted-fg">{serverLine(group, now())}</span>
		<button
			type="button"
			class="-mr-2 inline-flex h-9 items-center gap-1.5 rounded-md px-2.5 text-sm font-medium hover:bg-raised disabled:opacity-50"
			onclick={sync}
			disabled={busy || !!group.sync}
		>
			<svg
				aria-hidden="true"
				class="size-3.5"
				viewBox="0 0 24 24"
				fill="none"
				stroke="currentColor"
				stroke-width="2"
				stroke-linecap="round"
				stroke-linejoin="round"
			>
				<path d="M21 12a9 9 0 0 1-15.5 6.3L3 16M3 12a9 9 0 0 1 15.5-6.3L21 8M21 3v5h-5M3 21v-5h5" />
			</svg>
			Sync now
		</button>
	</div>
	{#if group.sync}
		<div
			role="status"
			aria-label={`Sync of ${group.name}`}
			class="flex flex-col gap-1.5 border-b bg-bg px-4 py-2.5 text-sm md:flex-row md:items-center md:gap-4 md:px-5"
		>
			<span class="shrink-0">{jobLine(group.sync)}</span>
			{#if group.sync.status === 'running' && group.sync.progressTotal > 0}
				<Progress
					label={jobLine(group.sync)}
					value={group.sync.progressDone}
					max={group.sync.progressTotal}
				/>
			{/if}
		</div>
	{/if}
	{#if failure}<div class="px-4 py-2 md:px-5"><ErrorState message={failure} /></div>{/if}
	{#each group.libraries as lib (lib.id)}
		<LibraryRow {lib} name={names.get(lib.id) ?? lib.title} {admin} {now} {onchanged} />
	{/each}
</section>
