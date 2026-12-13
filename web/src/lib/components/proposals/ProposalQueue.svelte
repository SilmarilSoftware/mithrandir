<script lang="ts">
	import { resolve } from '$app/paths';
	import { subscribeJobs, type Job } from '#lib/events.ts';
	import { libraryNames } from '#lib/library/names.ts';
	import type { ReviewQueue } from '#lib/proposals/queue.svelte.ts';
	import {
		reviewTabs,
		sourceLabel,
		stateLabel,
		type ProposalState,
		type ReviewTab
	} from '#lib/proposals/states.ts';
	import PosterStack from '../poster/PosterStack.svelte';
	import Button from '../ui/Button.svelte';
	import Dialog from '../ui/Dialog.svelte';
	import LibraryPicker from '../ui/LibraryPicker.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import LoadingState from '../shell/LoadingState.svelte';
	import AdditionTag from './AdditionTag.svelte';
	import StateBadge from './StateBadge.svelte';

	// The Review page's left pane: the proposals of every library under three
	// tabs, each row a link that opens the proposal on the right. With two or
	// more libraries a filter narrows it to one, and rows name their library
	// while it shows all of them. The Rejected tab can delete every proposal
	// it shows; onremoved hears which went.
	let {
		queue,
		libraries = [],
		currentId = '',
		tab = $bindable('waiting'),
		onfilteredout,
		onremoved
	}: {
		queue: ReviewQueue;
		libraries?: { id: string; title: string; serverName?: string }[];
		currentId?: string;
		tab?: ReviewTab;
		onfilteredout?: () => void;
		onremoved?: (ids: string[]) => void;
	} = $props();

	const rejectedCount = $derived(
		queue.counts.rejected === 1
			? '1 rejected proposal'
			: `${queue.counts.rejected} rejected proposals`
	);
	let clearing = $state(false);
	let busy = $state(false);
	async function deleteRejected() {
		clearing = false;
		busy = true;
		const ids = await queue.deleteRejected();
		busy = false;
		if (ids) onremoved?.(ids);
	}

	const filtered = $derived(libraries.length > 1);
	const named = $derived(filtered && !queue.library);
	const names = $derived(libraryNames(libraries));

	const shown = $derived(queue.inTab(tab));
	// Only a deliberate filter change closes a proposal. Applying or rejecting
	// one moves its row to another tab but keeps the outcome open.
	function filter(next: ReviewTab, library = queue.library) {
		tab = next;
		queue.library = library;
		if (currentId && !shown.some((p) => p.id === currentId)) onfilteredout?.();
	}

	// Rows say their state only where the tab does not: approved among the
	// waiting ones, and an apply still running or unconfirmed.
	const badged = (s: ProposalState) => s !== 'staged' && s !== 'applied' && s !== 'rejected';
	const films = (n: number) => (n === 1 ? '1 film' : `${n} films`);
	const empty: Record<ReviewTab, string> = {
		waiting:
			'Nothing is waiting. New proposals appear here after auto-categorize runs or when you send a chat draft to review.',
		in_plex: 'Nothing has been added to Plex yet.',
		rejected: 'Nothing has been rejected.'
	};

	// A categorize run that finishes stages new proposals. The stream holds
	// no history, so every ready reloads too, the first included: a run that
	// finished after the first load but before the stream listened would
	// otherwise never show.
	function onjob(job: Job) {
		if (job.type === 'proposals.categorize' && job.status === 'succeeded') void queue.load();
	}
	function onready() {
		void queue.load();
	}

	$effect(() => {
		void queue.load();
		return subscribeJobs(onjob, onready);
	});

	// The list scrolls on its own beside the open proposal (the Review page
	// caps its height on a wide screen), so the open row is brought into view
	// when it is opened from elsewhere or the list first draws. A reload keeps
	// wherever the person scrolled to.
	let rows = $state<HTMLElement>();
	$effect(() => {
		if (!rows || !currentId) return;
		rows
			.querySelector('[aria-current="page"]')
			?.parentElement?.scrollIntoView({ block: 'nearest' });
	});
</script>

<div class="flex min-h-0 flex-1 flex-col gap-4">
	{#if filtered}
		<LibraryPicker
			{libraries}
			value={queue.library}
			label="Library"
			all="All libraries"
			class="h-10 w-full max-w-none shrink-0"
			onpick={(id) => filter(tab, id)}
		/>
	{/if}

	<div role="group" aria-label="Show" class="flex shrink-0 flex-wrap gap-1.5">
		{#each reviewTabs as t (t.id)}
			<button
				type="button"
				aria-pressed={tab === t.id}
				class="rounded-full border px-3 py-1 text-sm text-muted-fg hover:text-fg aria-pressed:border-fg aria-pressed:bg-fg aria-pressed:font-semibold aria-pressed:text-bg"
				onclick={() => filter(t.id)}
			>
				{t.label} <span class="tabular-nums">{queue.counts[t.id]}</span>
			</button>
		{/each}
	</div>

	{#if tab === 'rejected' && queue.counts.rejected > 0}
		<Button
			variant="ghost"
			size="sm"
			class="shrink-0 self-start text-danger underline"
			disabled={busy}
			onclick={() => (clearing = true)}
		>
			Delete all rejected
		</Button>
	{/if}

	{#if queue.loading}
		<LoadingState label="Loading proposals…" />
	{:else if queue.failure}
		<ErrorState message={queue.failure} onretry={() => void queue.load()} />
	{:else if shown.length === 0}
		<p class="px-1 text-sm text-muted-fg">{empty[tab]}</p>
	{:else}
		<!-- The margin and padding leave room for a focused row's outline. -->
		<ul
			bind:this={rows}
			aria-label="Proposals"
			class="-m-1 flex min-h-0 flex-col gap-1 overflow-y-auto overscroll-contain p-1"
		>
			{#each shown as p (p.id)}
				<li aria-label={p.title}>
					<a
						href={resolve(`review/${p.id}`)}
						aria-current={p.id === currentId ? 'page' : undefined}
						aria-label={p.title}
						aria-describedby={p.outputId ? `adds-${p.id} row-${p.id}` : `row-${p.id}`}
						class="flex items-center gap-3 rounded-md p-2.5 hover:bg-raised/60 aria-[current=page]:bg-raised"
					>
						<span aria-hidden="true" class="relative flex w-16 shrink-0">
							<PosterStack items={p.posters ?? []} total={p.itemCount} max={3} size="sm" />
							{#if p.outputId}
								<!-- A plus on the first poster's corner: these films join a collection. -->
								<span
									class="absolute bottom-0 left-6 z-10 grid size-5 place-items-center rounded-full bg-accent text-accent-fg ring-2 ring-bg"
								>
									<svg viewBox="0 0 24 24" class="size-3">
										<path
											d="M12 5v14M5 12h14"
											stroke="currentColor"
											stroke-width="3.5"
											stroke-linecap="round"
										/>
									</svg>
								</span>
							{/if}
						</span>
						<span class="flex min-w-0 flex-1 flex-col items-start gap-0.5">
							<span class="max-w-full truncate text-sm font-medium">{p.title}</span>
							{#if p.outputId}
								<AdditionTag id={`adds-${p.id}`} title={p.outputTitle} />
							{/if}
							<span id={`row-${p.id}`} class="text-xs text-muted-fg">
								{#if named}{`${names.get(p.libraryId) ?? p.libraryTitle} · `}{/if}{sourceLabel[
									p.source
								]} · {films(p.itemCount)}{#if badged(p.state)}<span class="sr-only">
										, {stateLabel[p.state]}
									</span>{/if}
							</span>
						</span>
						{#if badged(p.state)}
							<span aria-hidden="true"><StateBadge state={p.state} /></span>
						{/if}
					</a>
				</li>
			{/each}
		</ul>
	{/if}
</div>

<Dialog
	bind:open={clearing}
	title="Delete all rejected?"
	description={`Delete ${rejectedCount}? They go away for good. Nothing in Plex changes.`}
>
	{#snippet footer()}
		<Button variant="ghost" onclick={() => (clearing = false)}>Cancel</Button>
		<Button variant="danger" disabled={busy} onclick={deleteRejected}>Delete all</Button>
	{/snippet}
</Dialog>
