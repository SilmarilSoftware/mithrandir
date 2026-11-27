<script lang="ts">
	import { api, problemDetail } from '$lib/api/client';
	import { connectJobs, type Job } from '$lib/events';
	import type { OutputDetail } from '$lib/outputs/drift';
	import Button from '../ui/Button.svelte';
	import { toast } from '../ui/toast.svelte';

	// Put a managed output in Plex back in line with the films Mithrandir
	// recorded: re-syncing queues output.resync, and the page follows the job
	// over the event stream and reloads once it succeeds. A failure says why.
	let { output, onsynced }: { output: OutputDetail; onsynced: () => Promise<void> | void } =
		$props();

	let phase = $state<'idle' | 'starting' | 'running'>('idle');
	let job = $state<Job>();
	let failure = $state('');
	let stop: (() => void) | undefined;
	// Events that arrive before the request answers, by job ID.
	let early: Record<string, Job> = {};

	const noun = $derived(output.kind === 'collection' ? 'collection' : 'playlist');

	$effect(() => () => stop?.());

	async function resync() {
		phase = 'starting';
		failure = '';
		early = {};
		stop?.();
		const stream = connectJobs(onjob);
		stop = stream.stop;
		await stream.ready;
		const { data, error } = await api.POST('/api/v1/outputs/{id}/resync', {
			params: { path: { id: output.id } }
		});
		if (!data) {
			end();
			failure = problemDetail(error, `Could not re-sync the ${noun}.`);
			return;
		}
		phase = 'running';
		track(early[data.job.id] ?? data.job);
	}

	function onjob(j: Job) {
		if (phase === 'starting') early[j.id] = j;
		else if (phase === 'running' && j.id === job?.id) track(j);
	}

	async function track(j: Job) {
		job = j;
		if (j.status === 'succeeded') {
			end();
			toast(`“${output.title}” matches Mithrandir's films again.`, 'success');
			await onsynced();
		} else if (j.status === 'failed') {
			end();
			failure = `The ${noun} was not re-synced: ${j.error ?? 'the re-sync failed'}.`;
		}
	}

	function end() {
		stop?.();
		stop = undefined;
		phase = 'idle';
		job = undefined;
	}
</script>

<div class="flex flex-wrap items-center gap-3">
	<p class="min-w-0 flex-1 text-xs text-muted-fg" role="status">
		{#if phase === 'starting'}Re-syncing…{:else if phase === 'running'}{job?.status === 'running'
				? 'Re-syncing it in Plex…'
				: 'Waiting to re-sync it in Plex…'}{:else}Re-sync adds the films Plex lacks and removes the
			ones Mithrandir did not add.{/if}
	</p>
	<Button variant="secondary" disabled={phase !== 'idle'} onclick={resync}>Re-sync</Button>
</div>
{#if failure}
	<p role="alert" class="text-sm text-danger">{failure}</p>
{/if}
