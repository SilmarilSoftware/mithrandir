<script lang="ts">
	import { resolve } from '$app/paths';
	import { subscribeJobs, type Job } from '$lib/events';
	import { ReviewQueue } from '$lib/proposals/queue.svelte';
	import type { ProposalState } from '$lib/proposals/states';
	import EmptyState from '../shell/EmptyState.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import LoadingState from '../shell/LoadingState.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';
	import StateBadge from './StateBadge.svelte';
	import StateFilter from './StateFilter.svelte';

	let { libraryId, initial = 'staged' }: { libraryId: string; initial?: ProposalState } = $props();

	// svelte-ignore state_referenced_locally
	const queue = new ReviewQueue(libraryId);
	// svelte-ignore state_referenced_locally
	let selected = $state(initial);
	const shown = $derived(queue.inState(selected));

	// A categorize run that finishes stages new proposals. A reconnect reloads
	// too, since the stream holds no history of what it missed.
	function onjob(job: Job) {
		if (job.type === 'proposals.categorize' && job.status === 'succeeded') void queue.load();
	}
	let connected = false;
	function onready() {
		if (connected) void queue.load();
		connected = true;
	}

	$effect(() => {
		void queue.load();
		return subscribeJobs(onjob, onready);
	});
</script>

{#if queue.loading}
	<LoadingState label="Loading proposals…" />
{:else if queue.failure}
	<ErrorState message={queue.failure} onretry={() => void queue.load()} />
{:else}
	<div class="flex flex-col gap-4">
		<StateFilter counts={queue.counts} bind:selected />
		{#if shown.length === 0}
			<EmptyState title="Nothing here">
				{selected === 'staged'
					? 'New proposals appear here after a categorization run.'
					: 'No proposals are in this state.'}
			</EmptyState>
		{:else}
			<List label="Proposals">
				{#each shown as p (p.id)}
					<ListItem label={p.title}>
						<a href={resolve(`/proposals/${p.id}`)} class="truncate font-medium hover:underline">
							{p.title}
						</a>
						<span class="text-sm text-muted-fg">
							{p.itemCount} items · {p.type} · {p.target}
						</span>
						{#if p.explanation}
							<span class="line-clamp-2 text-sm text-muted-fg">{p.explanation}</span>
						{/if}
						{#snippet actions()}<StateBadge state={p.state} />{/snippet}
					</ListItem>
				{/each}
			</List>
		{/if}
	</div>
{/if}
