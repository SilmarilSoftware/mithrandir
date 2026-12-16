<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import {
		categorizing,
		jobLine,
		libraryJobs,
		readyForChat,
		type HomeLibrary,
		type Job
	} from '#lib/home/home.ts';
	import { chatsIn, countOf } from '#lib/library/nouns.ts';
	import { cn } from '#lib/utils.ts';
	import OutputMore from '../outputs/OutputMore.svelte';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import Progress from '../ui/Progress.svelte';

	// One library that is on, as a row of Home's library table: its name
	// (which opens it), films or shows, how much chat can search, when it
	// synced and was auto-categorized, what waits for review, Chat and a small
	// menu. A TV library has no chat yet. On a phone the row stacks and the
	// numbers fold into one line.
	let {
		lib,
		name,
		admin,
		now,
		onchanged
	}: {
		lib: HomeLibrary;
		/** Its name, with its server when there are several. */
		name: string;
		admin: boolean;
		now: () => Date;
		onchanged: () => void;
	} = $props();

	let busy = $state(false);
	let failure = $state('');

	const jobs = $derived(libraryJobs(lib));
	const indexing = $derived(jobs.find((j) => j.type === 'index.library'));
	const sorting = $derived(jobs.find((j) => j.type === 'proposals.categorize'));
	const ready = $derived(readyForChat(lib));
	const size = $derived(countOf(lib.itemCount, lib.mediaType));
	const chat = $derived(chatsIn(lib.mediaType));
	const afterSync = $derived(lib.lastCategorize?.trigger === 'schedule');

	async function categorize() {
		[busy, failure] = [true, ''];
		const { error, response } = await api.POST('/api/v1/libraries/{id}/categorize', {
			params: { path: { id: lib.id } }
		});
		busy = false;
		if (!response.ok) failure = problemDetail(error, 'Could not start auto-categorize.');
		onchanged();
	}

	// A cell holding a running job stays on a phone, full width, under the name.
	const cell = (job: unknown) => (job ? 'max-md:order-last max-md:w-full' : 'hidden md:block');
</script>

{#snippet running(job: Job)}
	<div
		role="status"
		aria-label={`${name} ${jobLine(job, lib.mediaType)}`}
		class="flex flex-col gap-1 text-xs"
	>
		<span>{jobLine(job, lib.mediaType)}</span>
		{#if job.status === 'running' && job.progressTotal > 0}
			<Progress
				label={jobLine(job, lib.mediaType)}
				value={job.progressDone}
				max={job.progressTotal}
			/>
		{/if}
	</div>
{/snippet}

<!-- eslint-disable svelte/no-navigation-without-resolve -- the ?library= links build on resolved paths -->
<article
	aria-label={name}
	class="libraries-grid flex flex-wrap items-center gap-x-3 gap-y-1.5 border-b px-4 py-3 text-sm last:border-b-0 md:grid md:px-5"
>
	<a
		href={resolve(`libraries/${lib.id}`)}
		aria-label={`Browse ${name}`}
		class="group flex min-w-0 flex-1 items-center gap-1 font-semibold"
	>
		<span class="truncate group-hover:underline">{lib.title}</span>
		<svg
			aria-hidden="true"
			class="size-3.5 shrink-0 text-muted-fg"
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="2.2"
			stroke-linecap="round"
			stroke-linejoin="round"
		>
			<path d="m9 6 6 6-6 6" />
		</svg>
	</a>
	<span class="hidden tabular-nums md:block">{lib.itemCount}</span>
	<div class={cell(indexing)}>
		{#if indexing}
			{@render running(indexing)}
		{:else if !chat}
			<span class="text-muted-fg">No chat yet</span>
		{:else}
			<span class={cn('tabular-nums', lib.index.state === 'failed' && 'text-danger')}>{ready}</span>
		{/if}
	</div>
	<span class="hidden text-muted-fg md:block">
		{#if lib.syncedAt}<RelativeTime at={lib.syncedAt} {now} />{:else}Never{/if}
	</span>
	<div class={cell(sorting)}>
		{#if sorting}
			{@render running(sorting)}
		{:else if lib.lastCategorize?.status === 'failed'}
			<span class="text-danger">Failed</span>
		{:else if lib.lastCategorize}
			<span class="text-muted-fg">
				<RelativeTime at={lib.lastCategorize.finishedAt} {now} />{#if afterSync}<span
						class="block text-xs"
					>
						after sync
					</span>{/if}
			</span>
		{:else}
			<span class="text-muted-fg">Not yet</span>
		{/if}
	</div>
	<span class={lib.stagedProposals ? '' : 'hidden md:block'}>
		{#if lib.stagedProposals}
			<a
				href={`${resolve('review')}?library=${encodeURIComponent(lib.id)}`}
				class="font-medium whitespace-nowrap text-accent hover:underline"
			>
				{lib.stagedProposals} to review
			</a>
		{:else}<span class="text-muted-fg">None</span>{/if}
	</span>
	<div class="flex items-center justify-end gap-1">
		{#if chat}
			<a
				href={`${resolve('chat')}?library=${encodeURIComponent(lib.id)}`}
				class="inline-flex h-9 items-center rounded-md bg-raised px-3 hover:bg-muted"
			>
				Chat
			</a>
		{/if}
		{#if admin}
			<OutputMore
				label={`More for ${name}`}
				actions={[
					{ label: 'Auto-categorize', onselect: categorize, disabled: busy || categorizing(lib) }
				]}
			/>
		{/if}
	</div>
	<span class="w-full text-xs text-muted-fg md:hidden">
		{size}{chat ? ` · ${ready} ready for chat` : ''} · {lib.lastCategorize
			? 'auto-categorized'
			: 'not auto-categorized yet'}
	</span>
	{#if failure}<div class="w-full md:col-span-full"><ErrorState message={failure} /></div>{/if}
</article>
