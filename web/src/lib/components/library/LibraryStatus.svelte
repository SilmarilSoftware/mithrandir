<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.ts';
	import { subscribeJobs, type Job } from '#lib/events.ts';
	import { chatsIn } from '#lib/library/nouns.ts';
	import { indexPhrase, type IndexStatus } from '#lib/library/status.ts';
	import RelativeTime from '../poster/RelativeTime.svelte';

	// One quiet line under a library: when it last synced, how much of it chat
	// can search, and a link to its settings. The index part follows index
	// jobs live, and a library without chat, such as a TV library, has none.
	// The link moves to Settings › Libraries once that page exists.
	let {
		libraryId,
		mediaType = 'movie',
		syncedAt
	}: { libraryId: string; mediaType?: string; syncedAt?: string | null } = $props();

	let index = $state<IndexStatus | null>(null);

	// Only the newest load lands, so a slow answer never overwrites a newer one.
	let loads = 0;
	async function load() {
		const n = ++loads;
		const { data } = await api.GET('/api/v1/libraries/{id}/index', {
			params: { path: { id: libraryId } }
		});
		if (n === loads && data) index = data;
	}

	function onjob(job: Job) {
		if (job.type !== 'index.library') return;
		if (index?.job?.id === job.id && (job.status === 'queued' || job.status === 'running')) {
			index = { ...index, job };
		}
		void load();
	}

	$effect(() => {
		// A new library starts blank: neither another library's index nor a
		// load still on its way for it shows here.
		index = null;
		loads++;
		if (!chatsIn(mediaType)) return;
		void load();
		return subscribeJobs(onjob, () => void load());
	});
</script>

<p role="status" class="text-sm text-muted-fg">
	{#if syncedAt}Synced <RelativeTime at={syncedAt} />{:else}Not synced yet{/if}
	{#if index && chatsIn(mediaType)}· {indexPhrase(index, mediaType)}{/if}
	· <a href={resolve('settings/servers')} class="underline hover:text-fg">Library settings</a>
</p>
