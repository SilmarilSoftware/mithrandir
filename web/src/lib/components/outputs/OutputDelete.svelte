<script lang="ts">
	import { api, problemDetail } from '$lib/api/client';
	import { connectJobs, type Job } from '$lib/events';
	import { films, type OutputDetail } from '$lib/outputs/drift';
	import Button from '../ui/Button.svelte';
	import Dialog from '../ui/Dialog.svelte';
	import { toast } from '../ui/toast.svelte';

	// Delete a managed output from Plex, after a confirmation that names
	// what goes. Deleting queues output.delete; the page follows the job over
	// the event stream and leaves once it succeeds. A failure says why and
	// changes nothing.
	let { output, ondeleted }: { output: OutputDetail; ondeleted: () => Promise<void> | void } =
		$props();

	let confirming = $state(false);
	let phase = $state<'idle' | 'starting' | 'running'>('idle');
	let job = $state<Job>();
	let failure = $state('');
	let stop: (() => void) | undefined;
	// Events that arrive before the delete request answers, by job ID.
	let early: Record<string, Job> = {};

	const noun = $derived(output.kind === 'collection' ? 'collection' : 'playlist');
	const count = $derived((output.items ?? []).length);
	const busy = $derived(phase !== 'idle');

	$effect(() => () => stop?.());

	async function remove() {
		confirming = false;
		phase = 'starting';
		failure = '';
		early = {};
		stop?.();
		const stream = connectJobs(onjob);
		stop = stream.stop;
		await stream.ready;
		const { data, error } = await api.DELETE('/api/v1/outputs/{id}', {
			params: { path: { id: output.id } }
		});
		if (!data) {
			end();
			failure = problemDetail(error, `Could not delete the ${noun}.`);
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
			toast(`Deleted “${output.title}” from Plex.`, 'success');
			await ondeleted();
		} else if (j.status === 'failed') {
			end();
			failure = `The ${noun} was not deleted: ${j.error ?? 'the delete failed'}.`;
		}
	}

	function end() {
		stop?.();
		stop = undefined;
		phase = 'idle';
		job = undefined;
	}
</script>

<section aria-label="Delete" class="flex flex-col gap-2 border-t pt-6">
	<div class="flex flex-wrap items-center gap-3">
		<p class="min-w-0 flex-1 text-sm text-muted-fg" role="status">
			{#if phase === 'starting'}Deleting…{:else if phase === 'running'}{job?.status === 'running'
					? 'Deleting it from Plex…'
					: 'Waiting to delete it from Plex…'}{:else}Delete this {noun} from Plex. The films in it stay
				in your library.{/if}
		</p>
		<Button variant="danger" disabled={busy} onclick={() => (confirming = true)}>
			Delete {noun}
		</Button>
	</div>
	{#if failure}
		<p role="alert" class="text-sm text-danger">{failure}</p>
	{/if}
</section>

<Dialog
	bind:open={confirming}
	title={`Delete “${output.title}” from Plex?`}
	description={`The ${noun} goes from Plex for good. The ${films(count)} in it stay in your library.`}
>
	{#snippet footer()}
		<Button variant="outline" onclick={() => (confirming = false)}>Cancel</Button>
		<Button variant="danger" onclick={remove}>Delete</Button>
	{/snippet}
</Dialog>
