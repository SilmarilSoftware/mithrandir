<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import { JobFollower, notConnected, type Job } from '#lib/events.ts';
	import { countOf, nouns } from '#lib/library/nouns.ts';
	import type { OutputDetail } from '#lib/outputs/drift.ts';
	import Button from '../ui/Button.svelte';
	import Dialog from '../ui/Dialog.svelte';
	import { toast } from '../ui/toast.svelte';

	// Delete a managed output from Plex, after a confirmation that names
	// what goes. Deleting queues output.delete; the page follows the job over
	// the event stream and leaves once it succeeds. A failure says why and
	// changes nothing. With `menu`, another control asks (bind:this and call
	// ask()): it shows no button and says nothing until it runs, and `busy`
	// tells that control to wait.
	let {
		output,
		ondeleted,
		menu = false,
		busy = $bindable(false)
	}: {
		output: OutputDetail;
		ondeleted: () => Promise<void> | void;
		menu?: boolean;
		busy?: boolean;
	} = $props();

	let confirming = $state(false);
	let phase = $state<'idle' | 'starting' | 'running'>('idle');
	let job = $state<Job>();
	let failure = $state('');
	let follower: JobFollower | undefined;

	const noun = $derived(output.kind === 'collection' ? 'collection' : 'playlist');
	const count = $derived((output.items ?? []).length);
	$effect(() => () => follower?.stop());
	$effect.pre(() => {
		busy = phase !== 'idle';
	});

	/** Open the confirmation, unless a delete is already under way. */
	export function ask() {
		if (phase === 'idle') confirming = true;
	}

	async function remove() {
		confirming = false;
		phase = 'starting';
		failure = '';
		follower?.stop();
		follower = new JobFollower(track, lost);
		if (!(await follower.connect())) {
			end();
			failure = notConnected;
			return;
		}
		const { data, error } = await api.DELETE('/api/v1/outputs/{id}', {
			params: { path: { id: output.id } }
		});
		if (!data) {
			end();
			failure = problemDetail(error, `Could not delete the ${noun}.`);
			return;
		}
		phase = 'running';
		follower.follow(data.job);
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

<section
	aria-label="Delete"
	class={[
		'flex flex-col gap-2',
		!menu && 'border-t pt-6',
		menu && phase === 'idle' && !failure && 'sr-only'
	]}
>
	<div class="flex flex-wrap items-center gap-3">
		<p class={['min-w-0 flex-1 text-muted-fg', menu ? 'text-xs' : 'text-sm']} role="status">
			{#if phase === 'starting'}Deleting…{:else if phase === 'running'}{job?.status === 'running'
					? 'Deleting it from Plex…'
					: 'Waiting to delete it from Plex…'}{:else if !menu}Delete this {noun} from Plex. The {nouns(
					output.mediaType
				).many} in it stay in your library.{/if}
		</p>
		{#if !menu}
			<Button variant="danger" disabled={busy} onclick={ask}>Delete {noun}</Button>
		{/if}
	</div>
	{#if failure}
		<p role="alert" class="text-sm text-danger">{failure}</p>
	{/if}
</section>

<Dialog
	bind:open={confirming}
	title={`Delete “${output.title}” from Plex?`}
	description={`The ${noun} goes from Plex for good. The ${countOf(count, output.mediaType)} in it stay in your library.`}
>
	{#snippet footer()}
		<Button variant="outline" onclick={() => (confirming = false)}>Cancel</Button>
		<Button variant="danger" onclick={remove}>Delete</Button>
	{/snippet}
</Dialog>
