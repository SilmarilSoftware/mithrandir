<script lang="ts">
	import { setContext, untrack } from 'svelte';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import ProposalQueue from '$lib/components/proposals/ProposalQueue.svelte';
	import EmptyState from '$lib/components/shell/EmptyState.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import { ReviewQueue } from '$lib/proposals/queue.svelte';
	import { tabOf, type ProposalDetail, type ReviewTab } from '$lib/proposals/states';
	import { nav, refreshNav, selectLibrary } from '$lib/shell/nav.svelte';

	let { data, children } = $props();

	// Two panes: the queue on the left, the open proposal on the right. On a
	// phone only one shows: the queue at /review, the proposal at /review/{id}.
	const openId = $derived(page.params.id ?? '');
	const open = $derived(page.data.proposal as ProposalDetail | null | undefined);

	// Opening a proposal of another library makes that library the selected
	// one, so the queue beside it is its library's.
	$effect(() => {
		const lib = open?.libraryId;
		untrack(() => {
			if (lib && lib !== nav.libraryId) selectLibrary(lib);
		});
	});

	// The top bar's switcher picks the library whose queue this is.
	const libraryId = $derived(nav.libraryId || data.libraryId);
	const queue = $derived(libraryId ? new ReviewQueue(libraryId) : undefined);

	// The tab opens on the open proposal's (or a ?state= link's), then is the
	// person's to change.
	let tab = $state<ReviewTab>('waiting');
	$effect(() => {
		const want = open ? tabOf(open.state) : data.tab;
		untrack(() => {
			if (want) tab = want;
		});
	});

	// The proposal pane tells the queue and the top bar's count what changed.
	setContext('review:changed', (p: ProposalDetail) => {
		queue?.update(p);
		void refreshNav();
	});
</script>

<div class="flex flex-col gap-6 lg:grid lg:grid-cols-[20rem_minmax(0,1fr)] lg:gap-10">
	<aside
		aria-label="Review queue"
		class={['flex flex-col gap-4 lg:border-r lg:pr-6', openId && 'hidden lg:flex']}
	>
		<h1 class="text-2xl font-bold">Review</h1>
		{#if data.failure}
			<ErrorState message={data.failure} />
		{:else if !queue}
			<EmptyState title="No libraries yet">
				<a href={resolve('/settings/servers')} class="underline">Connect a Plex server</a> and sync a
				library first.
			</EmptyState>
		{:else}
			{#key queue}
				<ProposalQueue {queue} currentId={openId} bind:tab />
			{/key}
		{/if}
	</aside>
	<div class={['min-w-0', !openId && 'hidden lg:block']}>
		{@render children()}
	</div>
</div>
