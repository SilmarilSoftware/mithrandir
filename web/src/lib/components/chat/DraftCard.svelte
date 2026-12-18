<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import Poster from '../poster/Poster.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import { buttonVariants } from '../ui/button';
	import Button from '../ui/Button.svelte';
	import { countOf, nouns } from '#lib/library/nouns.ts';
	import { draftFields, draftKicker, stageError, type ChatDraft } from './draft';

	let {
		draft,
		libraryId,
		mediaType,
		onstaged
	}: {
		draft: ChatDraft;
		/** Available titles link back to this library. */
		libraryId?: string;
		/** The chat's library's media type, for its words: films or shows. */
		mediaType?: string;
		onstaged: (proposalId: string) => void;
	} = $props();

	const f = $derived(draftFields(draft));
	const items = $derived(draft.items ?? []);
	const missing = $derived(Math.max(0, f.itemCount - items.length));
	let rail: HTMLUListElement;
	let previous = $state(false);
	let next = $state(false);

	function measure() {
		previous = rail.scrollLeft > 1;
		next = rail.scrollLeft + rail.clientWidth < rail.scrollWidth - 1;
	}

	// Leave one poster from the last page in sight as a landmark.
	function page(direction: number) {
		const overlap = rail.firstElementChild?.clientWidth ?? 0;
		rail.scrollBy({ left: direction * Math.max(rail.clientWidth / 2, rail.clientWidth - overlap) });
	}

	const caption = (item: { title: string; year?: number }) =>
		item.year ? `${item.title} (${item.year})` : item.title;
	let staging = $state(false);
	let error = $state('');

	// Send to review stages the draft as a proposal. Edit does the same and
	// opens it in Review, where its title, description and items are edited.
	async function stage(open: boolean) {
		staging = true;
		error = '';
		const {
			data,
			error: problem,
			response
		} = await api.POST('/api/v1/chat-drafts/{id}/stage', {
			params: { path: { id: draft.id } }
		});
		staging = false;
		if (!data) {
			error = stageError(response.status, f.target, problemDetail(problem, ''));
			return;
		}
		onstaged(data.id);
		if (open) void goto(resolve(`review/${data.id}`));
	}
</script>

<article
	aria-label={`Draft: ${f.title}`}
	class={[
		'@container flex w-full min-w-0 flex-col gap-3 rounded-lg border bg-surface p-4 shadow-sm',
		draft.replaced && !draft.proposalId && 'border-dashed bg-surface/50'
	]}
>
	<header class="flex flex-col gap-3 @2xl:flex-row @2xl:items-center @2xl:justify-between">
		<div class="flex min-w-0 flex-1 flex-col gap-1 wrap-anywhere">
			<div class="flex items-center justify-between gap-2">
				<span class="text-xs font-semibold tracking-wider text-accent uppercase">
					{#if f.collection}<span aria-hidden="true">+</span>{/if}
					{draftKicker(f)}
				</span>
				{#if previous || next}
					<div class="-my-1 flex gap-1">
						{#each [-1, 1] as direction (direction)}
							<Button
								size="icon"
								variant="outline"
								class="rounded-full"
								aria-label={`${direction < 0 ? 'Previous' : 'Next'} ${nouns(mediaType).many}`}
								disabled={direction < 0 ? !previous : !next}
								onclick={() => page(direction)}
							>
								<svg
									aria-hidden="true"
									viewBox="0 0 24 24"
									fill="none"
									stroke="currentColor"
									stroke-width="2"
									stroke-linecap="round"
									stroke-linejoin="round"
									class={['size-4', direction < 0 && 'rotate-180']}
								>
									<path d="m9 5 7 7-7 7" />
								</svg>
							</Button>
						{/each}
					</div>
				{/if}
			</div>
			<h3 class="text-2xl leading-tight font-semibold tracking-tight">{f.title}</h3>
			<p class="text-sm text-muted-fg">
				{f.explanation}
				<span class="font-medium whitespace-nowrap text-fg">
					{countOf(f.itemCount, mediaType)}.
				</span>
			</p>
		</div>
		{#if draft.proposalId}
			<div class="flex items-center justify-between gap-3">
				<span class="rounded-full bg-success-soft px-2.5 py-1 text-xs font-medium text-success">
					In review
				</span>
				<a
					href={resolve(`review/${draft.proposalId}`)}
					class={buttonVariants({ variant: 'secondary', class: 'h-11 @2xl:h-10' })}
				>
					Open in Review <span aria-hidden="true">→</span>
				</a>
			</div>
		{:else if draft.replaced}
			<span class="text-sm text-muted-fg">Replaced by a newer version below</span>
		{:else}
			<div class="flex flex-col gap-1.5">
				<div class="flex gap-2">
					<Button
						variant="secondary"
						class="h-11 flex-1 @2xl:h-10"
						title="Send this draft to Review and edit it there"
						onclick={() => stage(true)}
						disabled={staging}
					>
						Edit
					</Button>
					<Button class="h-11 grow @2xl:h-10" onclick={() => stage(false)} disabled={staging}>
						{staging ? 'Sending…' : 'Send to review'}
					</Button>
				</div>
				<p class="text-center text-xs text-muted-fg">You confirm changes in Review.</p>
			</div>
		{/if}
	</header>
	{#if error}<ErrorState message={error} />{/if}
	{#if draft.proposalDeleted && !draft.proposalId}
		<p class="text-sm text-muted-fg">
			Its proposal was deleted from Review. You can send it again.
		</p>
	{/if}
	<ul
		aria-label="Items"
		bind:this={rail}
		bind:clientWidth={null, measure}
		onscroll={measure}
		class="-m-1 grid snap-x snap-mandatory grid-flow-col overflow-x-auto overscroll-x-contain scroll-px-1 p-1 motion-safe:scroll-smooth [--cols:2] @min-[18rem]:[--cols:3] @min-[25rem]:[--cols:4] @min-[31rem]:[--cols:5] @min-[37rem]:[--cols:6] @min-[43rem]:[--cols:7]"
	>
		{#each items as item (item.id)}
			<li class="min-w-0 snap-start">
				{#snippet details()}
					<div class="title">
						<div class="cover">
							<Poster
								itemId={item.id}
								title={item.title}
								sizes="7rem"
								class="rounded-sm shadow-sm ring-1 ring-border"
							/>
						</div>
						<span
							class="line-clamp-3 text-sm leading-4 font-medium wrap-anywhere"
							title={caption(item)}
						>
							{caption(item)}
						</span>
					</div>
				{/snippet}
				{#if libraryId}
					<a
						href={resolve(`libraries/${libraryId}/items/${item.id}`)}
						aria-label={caption(item)}
						class="block rounded-sm hover:text-accent focus-visible:text-accent"
					>
						{@render details()}
					</a>
				{:else}
					{@render details()}
				{/if}
			</li>
		{/each}
	</ul>
	{#if missing}
		<p class="text-sm text-muted-fg">
			{countOf(missing, mediaType)}
			{missing === 1 ? 'is' : 'are'} no longer in the library.
		</p>
	{/if}
</article>

<style>
	/* Keep whole posters on screen at the ends of the strip. */
	ul {
		--gap: 0.75rem;
		gap: var(--gap);
		grid-auto-columns: calc((100% + var(--gap)) / var(--cols) - var(--gap));
	}
	.title {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	/* In a short window, leave the reply above the draft in view. */
	@media (height < 40rem) {
		@container (width >= 40rem) {
			ul {
				--cols: 4;
			}
			ul:has(> :nth-child(5)) {
				grid-template-rows: repeat(2, auto);
			}
			.title {
				flex-direction: row;
				align-items: center;
			}
			.cover {
				flex: 0 0 2.5rem;
			}
		}
	}
</style>
