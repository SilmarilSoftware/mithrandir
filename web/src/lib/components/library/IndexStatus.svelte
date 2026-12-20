<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { subscribeJobs, type Job } from '#lib/events.ts';
	import { session } from '#lib/session.svelte.ts';
	import { timeLeft } from '#lib/time.ts';
	import ErrorState from '../shell/ErrorState.svelte';
	import Card from '../ui/Card.svelte';
	import Progress from '../ui/Progress.svelte';

	type Status = components['schemas']['IndexStatusOutputBody'];

	let { libraryId }: { libraryId: string } = $props();

	let status = $state<Status | null>(null);
	let failure = $state('');

	// Only the newest load lands, so a slow answer never overwrites a newer one.
	let loads = 0;
	async function load() {
		const n = ++loads;
		const { data, error } = await api.GET('/api/v1/libraries/{id}/index', {
			params: { path: { id: libraryId } }
		});
		if (n !== loads) return;
		if (data) [status, failure] = [data, ''];
		else failure = problemDetail(error, 'Could not load the semantic index.');
	}

	// Any index job may be this library's, such as one a sync queued. The job
	// shown moves on at once; the reload brings the counts.
	function onjob(job: Job) {
		if (job.type !== 'index.library') return;
		if (status?.job?.id === job.id && (job.status === 'queued' || job.status === 'running')) {
			status = { ...status, job };
		}
		void load();
	}

	$effect(() => {
		void load();
		return subscribeJobs(onjob, () => void load());
	});

	const job = $derived(status?.job);
	const left = $derived(timeLeft(status?.remainingSeconds));
	const admin = $derived(session.user?.role === 'admin');
</script>

<Card
	title="Semantic index"
	description="Mithrandir describes each movie or show in a short text and embeds it with your embedding model, so chat can find them by what they are about. It catches up after each sync."
>
	{#if failure}
		<ErrorState message={failure} onretry={() => void load()} />
	{/if}

	{#if status?.unavailable}
		<p class="text-sm text-muted-fg">
			{status.unavailable}.
			{#if admin}
				<a href={resolve('settings/models')} class="underline">Pick an embedding model</a>
			{:else}
				Ask an admin to pick one.
			{/if}
		</p>
	{/if}

	{#if status?.state === 'building' && job}
		<div role="status" class="flex flex-col gap-2 text-sm">
			{#if job.status === 'queued'}
				<span>Waiting to start.</span>
			{:else if job.progressTotal > 0}
				<span>
					{job.progressDone} of {job.progressTotal} changed titles embedded{left ? `, ${left}` : ''}
				</span>
				<Progress label="Indexing progress" value={job.progressDone} max={job.progressTotal} />
			{:else}
				<span>Getting the embedding model ready…</span>
			{/if}
		</div>
	{:else if status?.state === 'failed'}
		<ErrorState
			message={`Indexing stopped: ${status.error || 'unknown error'}. It continues after the next sync.`}
		/>
		{#if status.readyAt}
			<p class="text-sm text-muted-fg">Chat keeps using the previous index until then.</p>
		{/if}
	{:else if status?.state === 'ready'}
		<p role="status" class="text-sm">
			Ready. {status.itemsTotal} titles indexed{status.model ? ` with ${status.model}` : ''}.
		</p>
	{:else if status?.state === 'none' && !status.unavailable}
		<p class="text-sm text-muted-fg">Not indexed yet. The index is built after the next sync.</p>
	{/if}
</Card>
