<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import { JobFollower, notConnected, type Job } from '#lib/events.ts';
	import { capitalized, countOf, nouns } from '#lib/library/nouns.ts';
	import type { OutputDetail } from '#lib/outputs/drift.ts';
	import Button from '../ui/Button.svelte';
	import Dialog from '../ui/Dialog.svelte';
	import { toast } from '../ui/toast.svelte';

	// One direction of syncing a managed output with Plex. Sync from Plex
	// queues output.pull, which records the films Plex holds in it now and
	// writes nothing to Plex. Sync to Plex queues output.resync, which adds
	// and removes films in Plex until it matches Mithrandir; it changes Plex,
	// so it asks first. Another control starts it (bind:this and call
	// start()): it says nothing until it runs, then follows the job over the
	// event stream and reloads once it succeeds. A failure says why, and
	// `busy` tells that control to wait.
	let {
		output,
		direction,
		onsynced,
		busy = $bindable(false)
	}: {
		output: OutputDetail;
		direction: 'from' | 'to';
		onsynced: () => Promise<void> | void;
		busy?: boolean;
	} = $props();

	let confirming = $state(false);
	let phase = $state<'idle' | 'starting' | 'running'>('idle');
	let job = $state<Job>();
	let failure = $state('');
	let follower: JobFollower | undefined;

	const noun = $derived(output.kind === 'collection' ? 'collection' : 'playlist');
	const items = $derived(nouns(output.mediaType));
	const films = (n: number) => countOf(n, output.mediaType);
	const words = $derived(
		direction === 'from'
			? { verb: 'sync from Plex', doing: 'Syncing from Plex…', past: 'synced from Plex' }
			: { verb: 'sync to Plex', doing: 'Syncing to Plex…', past: 'synced to Plex' }
	);
	// What Sync to Plex changes, as of the last sync, when it saw a change.
	const change = $derived.by(() => {
		const count = (output.items ?? []).length;
		const adds = (output.drift.notInPlex ?? []).length;
		const removes = (output.drift.inPlexOnly ?? []).length;
		if (output.drift.status !== 'drifted' || (!adds && !removes)) {
			return `Plex gets exactly the ${films(count)} Mithrandir has for this ${noun}. A ${items.one} added to it in Plex is taken out of the ${noun}; it stays in your library.`;
		}
		const parts = [];
		if (adds) parts.push(`puts back ${films(adds)}`);
		if (removes) parts.push(`takes out ${films(removes)} added in Plex`);
		return `As of the last sync, this ${parts.join(' and ')}. ${capitalized(items.many)} stay in your library.`;
	});

	$effect(() => () => follower?.stop());
	$effect.pre(() => {
		busy = phase !== 'idle';
	});

	/** Sync from Plex now; Sync to Plex after the confirmation. */
	export function start() {
		if (phase !== 'idle') return;
		if (direction === 'to') confirming = true;
		else void run();
	}

	async function run() {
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
		const params = { params: { path: { id: output.id } } };
		const { data, error } =
			direction === 'from'
				? await api.POST('/api/v1/outputs/{id}/pull', params)
				: await api.POST('/api/v1/outputs/{id}/resync', params);
		if (!data) {
			end();
			failure = problemDetail(error, `Could not ${words.verb}.`);
			return;
		}
		phase = 'running';
		follower.follow(data.job);
	}

	async function track(j: Job) {
		job = j;
		if (j.status === 'succeeded') {
			end();
			toast(
				direction === 'from'
					? `Mithrandir now has the ${items.many} “${output.title}” holds in Plex.`
					: `“${output.title}” in Plex matches Mithrandir again.`,
				'success'
			);
			await onsynced();
		} else if (j.status === 'failed') {
			end();
			failure = `The ${noun} was not ${words.past}: ${j.error ?? 'the sync failed'}.`;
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

<p class={['text-xs text-muted-fg', phase === 'idle' && 'sr-only']} role="status">
	{#if phase !== 'idle'}{phase === 'running' && job?.status !== 'running'
			? `Waiting to ${words.verb}…`
			: words.doing}{/if}
</p>
{#if failure}
	<p role="alert" class="text-sm text-danger">{failure}</p>
{/if}

{#if direction === 'to'}
	<Dialog
		bind:open={confirming}
		title={`Make “${output.title}” in Plex match Mithrandir?`}
		description={change}
	>
		{#snippet footer()}
			<Button variant="outline" onclick={() => (confirming = false)}>Cancel</Button>
			<Button onclick={run}>Sync to Plex</Button>
		{/snippet}
	</Dialog>
{/if}
