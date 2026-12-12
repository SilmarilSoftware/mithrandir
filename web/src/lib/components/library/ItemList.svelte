<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';
	import { browseHref, filterChips, type BrowseQuery } from '#lib/library/browse.ts';
	import PosterGrid from '../poster/PosterGrid.svelte';
	import EmptyState from '../shell/EmptyState.svelte';
	import Button from '../ui/Button.svelte';
	import Input from '../ui/Input.svelte';
	import FilterChips from './FilterChips.svelte';
	import Pager from './Pager.svelte';

	type Page = components['schemas']['ItemsOutputBody'];

	// A library's films: a title search, filter chips and a poster grid with
	// an "In a proposal" badge, a page at a time.
	let { libraryId, query, page }: { libraryId: string; query: BrowseQuery; page: Page } = $props();

	const base = $derived(resolve(`libraries/${libraryId}`));
	const items = $derived(page.items ?? []);
	const chips = $derived(filterChips(base, query, page.filters ?? { decades: [], genres: [] }));
	const filtered = $derived(Boolean(query.q || query.decade || query.genre || query.collection));
	const first = $derived(page.total === 0 ? 0 : page.offset + 1);
	const last = $derived(page.offset + items.length);
	const at = (offset: number) => browseHref(base, { ...query, offset: Math.max(0, offset) });
</script>

<div class="flex flex-col gap-6">
	<form method="GET" action={base} role="search" class="flex max-w-md gap-2">
		<Input
			type="search"
			name="q"
			value={query.q}
			aria-label="Search titles"
			placeholder="Search titles"
			class="h-11"
		/>
		{#if query.decade}<input type="hidden" name="decade" value={query.decade} />{/if}
		{#if query.genre}<input type="hidden" name="genre" value={query.genre} />{/if}
		{#if query.collection}<input type="hidden" name="collection" value={query.collection} />{/if}
		<Button type="submit" variant="outline" class="h-11">Search</Button>
	</form>

	<FilterChips {chips} />

	{#if items.length === 0}
		<EmptyState
			title={query.q
				? `No titles match “${query.q}”.`
				: filtered
					? 'No films match this filter.'
					: 'This library has no movies yet.'}
		/>
	{:else}
		<PosterGrid
			{items}
			label="Movies"
			href={(film) => resolve(`libraries/${libraryId}/items/${film.id}`)}
		>
			{#snippet badge(film)}
				{#if film.inProposal}
					<span class="rounded-full bg-bg/85 px-2 py-1 text-xs font-semibold text-accent">
						In a proposal
					</span>
				{/if}
			{/snippet}
		</PosterGrid>
		<Pager
			{first}
			{last}
			total={page.total}
			previous={page.offset > 0 ? at(page.offset - page.limit) : ''}
			next={last < page.total ? at(page.offset + page.limit) : ''}
		/>
	{/if}
</div>
