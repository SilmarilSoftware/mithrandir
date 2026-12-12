<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import { JobFollower, notConnected, type Job } from '#lib/events.ts';
	import type { OutputDetail } from '#lib/outputs/drift.ts';
	import Button from '../ui/Button.svelte';
	import { toast } from '../ui/toast.svelte';

	// Put a managed output in Plex back in line with the films Mithrandir
	// recorded: re-syncing queues output.resync, and the page follows the job
	// over the event stream and reloads once it succeeds. A failure says why.
	// With `menu`, another control starts it (bind:this and call resync()):
	// it shows no button and says nothing until it runs, and `busy` tells
	// that control to wait.
	let {
		output,
		onsynced,
		menu = false,
		busy = $bindable(false)
	}: {
		output: OutputDetail;
		onsynced: () => Promise<void> | void;
		menu?: boolean;
		busy?: boolean;
	} = $props();

	let phase = $state<'idle' | 'starting' | 'running'>('idle');
	let job = $state<Job>();
	let failure = $state('');
	let follower: JobFollower | undefined;

	const noun = $derived(output.kind === 'collection' ? 'collection' : 'playlist');

	$effect(() => () => follower?.stop());
	$effect.pre(() => {
		busy = phase !== 'idle';
	});

	export async function resync() {
		if (phase !== 'idle') return;
		phase = 'starting';
		failure = '';
		follower?.stop();
		follower = new JobFollower(track, lost);
		if (!(await follower.connect())) {
			end();
			failure = notConnected;
			return;
		}
		const { data, error } = await api.POST('/api/v1/outputs/{id}/resync', {
			params: { path: { id: output.id } }
		});
		if (!data) {
			end();
			failure = problemDetail(error, `Could not re-sync the ${noun}.`);
			return;
		}
		phase = 'running';
		follower.follow(data.job);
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

	function lost(message: string) {
		end();
		failure = message;
	}

	function end() {
		follower?.stop();
		follower = undefined;
		phase = 'idle';
		job = undefined;
	}
</script>

<div class={['flex flex-wrap items-center gap-3', menu && phase === 'idle' && 'sr-only']}>
	<p class="min-w-0 flex-1 text-xs text-muted-fg" role="status">
		{#if phase === 'starting'}Re-syncing…{:else if phase === 'running'}{job?.status === 'running'
				? 'Re-syncing it in Plex…'
				: 'Waiting to re-sync it in Plex…'}{:else if !menu}Re-sync adds the films Plex lacks and
			removes the ones Mithrandir did not add.{/if}
	</p>
	{#if !menu}
		<Button variant="secondary" disabled={phase !== 'idle'} onclick={resync}>Re-sync</Button>
	{/if}
</div>
{#if failure}
	<p role="alert" class="text-sm text-danger">{failure}</p>
{/if}
