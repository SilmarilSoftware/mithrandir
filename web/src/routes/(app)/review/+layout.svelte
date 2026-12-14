<script lang="ts">
	import { setContext, untrack } from 'svelte';
	import { afterNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { MediaQuery } from 'svelte/reactivity';
	import ProposalQueue from '#lib/components/proposals/ProposalQueue.svelte';
	import EmptyState from '#lib/components/shell/EmptyState.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import { libraryFilter, ReviewQueue } from '#lib/proposals/queue.svelte.ts';
	import { tabOf, type ProposalDetail, type ReviewTab } from '#lib/proposals/states.ts';
	import { refreshNav } from '#lib/shell/nav.svelte.ts';

	let { data, children } = $props();

	// Two panes: the queue on the left, the open proposal on the right. On a
	// phone only one shows: the queue at /review, the proposal at /review/{id}.
	const openId = $derived(page.params.id ?? '');
	const open = $derived(page.data.proposal as ProposalDetail | null | undefined);

	// One queue for every library. Each time a ?library= link is followed it
	// narrows the queue, even to the library it named before; in between the
	// filter is the person's to change, and opening a proposal keeps it.
	const queue = new ReviewQueue(untrack(() => data.library));
	afterNavigate(({ to }) => {
		const want = libraryFilter(data.libraries, to?.url.searchParams.get('library') ?? null);
		if (want) queue.library = want;
		// Back can reopen a proposal from before a library change.
		if (open && queue.library && queue.library !== open.libraryId) queue.library = open.libraryId;
	});

	// The tab opens on the open proposal's (or a ?state= link's), then is the
	// person's to change.
	let tab = $state<ReviewTab>('waiting');
	$effect(() => {
		const want = open ? tabOf(open.state) : data.tab;
		untrack(() => {
			if (want) tab = want;
		});
	});

	// Side by side (Tailwind's lg width and up), with no proposal open, the
	// first in the queue's tab and library opens in place of /review, so Back
	// leaves Review rather than landing here again. On a phone the queue is
	// the page, so nothing opens by itself.
	const sideBySide = new MediaQuery('min-width: 64rem');
	const firstId = $derived(queue.loading ? '' : (queue.inTab(tab)[0]?.id ?? ''));
	$effect(() => {
		if (openId || !firstId || !sideBySide.current) return;
		void goto(resolve(`review/${firstId}`), { replace: true, reset: false });
	});

	// The proposal pane tells the queue and the top bar's count what changed.
	setContext('review:changed', (p: ProposalDetail) => {
		queue.update(p);
		void refreshNav();
	});

	// A deleted proposal leaves the queue, and the next one in its tab opens
	// (or none, on the last).
	setContext('review:deleted', (id: string) => {
		const next = queue.remove(id, tab);
		void goto(next ? resolve(`review/${next.id}`) : resolve('review'));
	});

	// Deleting every rejected proposal closes the open one if it was among them.
	function removed(ids: string[]) {
		if (ids.includes(openId)) void goto(resolve('review'));
	}
</script>

<div class="flex flex-col gap-6 lg:grid lg:grid-cols-[20rem_minmax(0,1fr)] lg:gap-10">
	<!-- On a wide screen the queue stays in place beside the proposal and its
	     list scrolls on its own; the height leaves room for the top bar, its
	     border and the page's padding. A phone shows one pane, which scrolls the page. -->
	<aside
		aria-label="Review queue"
		class={[
			'flex flex-col gap-4 lg:sticky lg:top-20 lg:h-[calc(100dvh-7.5rem-1px)] lg:self-start lg:border-r lg:pr-6',
			openId && 'hidden lg:flex'
		]}
	>
		<h1 class="text-2xl font-bold">Review</h1>
		{#if data.failure}
			<ErrorState message={data.failure} />
		{:else if !data.libraries.length}
			<EmptyState title="No libraries yet">
				<a href={resolve('settings/servers')} class="underline">Connect a Plex server</a> and sync a library
				first.
			</EmptyState>
		{:else}
			<ProposalQueue
				{queue}
				libraries={data.libraries}
				currentId={openId}
				onfilteredout={() => void goto(resolve('review'), { reset: false })}
				onremoved={removed}
				bind:tab
			/>
		{/if}
	</aside>
	<div class={['min-w-0', !openId && 'hidden lg:block']}>
		{@render children()}
	</div>
</div>
