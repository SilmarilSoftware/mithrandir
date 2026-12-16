<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import CategorizeAfterSync from '#lib/components/library/CategorizeAfterSync.svelte';
	import CategorizeBatchSize from '#lib/components/library/CategorizeBatchSize.svelte';
	import LibrarySwitches from '#lib/components/library/LibrarySwitches.svelte';
	import SyncSchedule from '#lib/components/library/SyncSchedule.svelte';
	import EmptyState from '#lib/components/shell/EmptyState.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';

	let { data } = $props();

	// svelte-ignore state_referenced_locally
	let libraries = $state(data.libraries);

	async function setEnabled(id: string, enabled: boolean): Promise<string> {
		const res = await api.PUT('/api/v1/admin/libraries/{id}', {
			params: { path: { id } },
			body: { enabled }
		});
		if (!res.data) return problemDetail(res.error, 'Could not change the library.');
		const updated = res.data;
		libraries = libraries.map((l) => (l.id === id ? updated : l));
		return '';
	}
</script>

<PageHeader
	title="Libraries"
	description="Mithrandir syncs, indexes and auto-categorizes only the libraries you turn on. Turning one on syncs it now; turning one off keeps what it has."
/>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else if libraries.length === 0}
	<EmptyState title="No libraries yet">
		Connect a server in <a class="underline" href={resolve('settings/servers')}>Plex servers</a>,
		and its movie and TV libraries show here.
	</EmptyState>
{:else}
	<LibrarySwitches {libraries} onchange={setEnabled} />
{/if}
{#if data.sync}
	<div class="mt-6"><SyncSchedule intervalSeconds={data.sync.intervalSeconds} /></div>
{/if}
{#if data.categorize}
	<div class="mt-6"><CategorizeAfterSync afterSync={data.categorize.afterSync} /></div>
	<div class="mt-6"><CategorizeBatchSize batchSize={data.categorize.batchSize} /></div>
{/if}
