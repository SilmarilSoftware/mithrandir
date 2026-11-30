<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '$lib/api/client';
	import type { components } from '$lib/api/schema';
	import { connectJobs, type Job } from '$lib/events';
	import { films, type OutputDetail } from '$lib/outputs/drift';
	import PosterGrid from '../poster/PosterGrid.svelte';
	import ItemGrid from '../proposals/ItemGrid.svelte';
	import ItemSearch from '../proposals/ItemSearch.svelte';
	import Button from '../ui/Button.svelte';
	import Dialog from '../ui/Dialog.svelte';
	import { toast } from '../ui/toast.svelte';

	type Item = components['schemas']['ItemSummary'];

	// A managed output's films, and editing them: remove and add films, then
	// Save to Plex queues output.update, which writes only the difference.
	// The page follows the job over the event stream and reloads the output
	// when it succeeds; a failure keeps the edit so it can be saved again.
	let { output, onsaved }: { output: OutputDetail; onsaved: () => Promise<void> | void } = $props();

	const items = $derived(output.items ?? []);
	let editing = $state(false);
	let adding = $state(false);
	let draft = $state<Item[]>([]);
	let phase = $state<'idle' | 'starting' | 'running'>('idle');
	let job = $state<Job>();
	let failure = $state('');
	let stop: (() => void) | undefined;
	// Events that arrive before the save request answers, by job ID.
	let early: Record<string, Job> = {};

	const ids = $derived(draft.map((i) => i.id));
	const changed = $derived(ids.join() !== items.map((i) => i.id).join());
	const busy = $derived(phase !== 'idle');
	const filmHref = (f: { id: string }) => resolve(`/libraries/${output.libraryId}/items/${f.id}`);

	$effect(() => () => stop?.());

	function edit() {
		draft = [...items];
		failure = '';
		editing = true;
	}

	async function save() {
		phase = 'starting';
		failure = '';
		early = {};
		stop?.();
		const stream = connectJobs(onjob);
		stop = stream.stop;
		await stream.ready;
		const { data, error } = await api.PUT('/api/v1/outputs/{id}/items', {
			params: { path: { id: output.id } },
			body: { itemIds: ids }
		});
		if (!data) {
			end();
			failure = problemDetail(error, 'Could not save the films.');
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
			await onsaved();
			editing = false;
			toast('Saved to Plex.', 'success');
		} else if (j.status === 'failed') {
			end();
			failure = `Plex was not updated as asked: ${j.error ?? 'the update failed'}. The recorded films are unchanged; save again to retry.`;
		}
	}

	function end() {
		stop?.();
		stop = undefined;
		phase = 'idle';
		job = undefined;
	}
</script>

<section aria-label="Films" class="flex flex-col gap-3">
	<div class="flex flex-wrap items-baseline gap-x-3 gap-y-2">
		<h3 class="text-xl font-semibold">Films</h3>
		<p class="flex-1 text-sm text-muted-fg">{films(editing ? draft.length : items.length)}</p>
		{#if !editing}
			<Button variant="outline" size="sm" onclick={edit}>Add or remove films</Button>
		{/if}
	</div>
	{#if editing}
		<ItemGrid
			items={draft}
			editable
			disabled={busy}
			onremove={(id) => (draft = draft.filter((i) => i.id !== id))}
			onadd={() => (adding = true)}
		/>
		{#if failure}
			<p role="alert" class="text-sm text-danger">{failure}</p>
		{/if}
		<div
			class="sticky bottom-14 z-10 -mx-4 flex flex-wrap items-center gap-3 border-t bg-surface px-4 py-4 md:bottom-4 md:mx-0 md:rounded-lg md:border md:px-5 md:shadow-lg"
		>
			<p class="min-w-0 flex-1 text-sm text-muted-fg" role="status">
				{#if phase === 'starting'}Saving…{:else if phase === 'running'}{job?.status === 'running'
						? 'Changing it in Plex…'
						: 'Waiting to change it in Plex…'}{:else}Nothing changes in Plex until you save.{/if}
			</p>
			<Button variant="ghost" disabled={busy} onclick={() => (editing = false)}>Cancel</Button>
			<Button disabled={busy || !changed || draft.length === 0} onclick={save}>Save to Plex</Button>
		</div>
	{:else}
		<PosterGrid {items} label="Titles" href={filmHref} />
	{/if}
</section>

<Dialog bind:open={adding} title="Add a film" description="Search the library for a film to add.">
	<ItemSearch
		libraryId={output.libraryId}
		exclude={ids}
		disabled={busy}
		onadd={(item) => (draft = [...draft, item])}
	/>
</Dialog>
