<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';
	import { browseHref, filterChips, type BrowseQuery } from '#lib/library/browse.ts';
	import { capitalized, countOf, nouns } from '#lib/library/nouns.ts';
	import PosterGrid from '../poster/PosterGrid.svelte';
	import EmptyState from '../shell/EmptyState.svelte';
	import Button from '../ui/Button.svelte';
	import Input from '../ui/Input.svelte';
	import Field from '../ui/Field.svelte';
	import Dropdown from '../ui/Dropdown.svelte';
	import Sheet from '../ui/Sheet.svelte';
	import { buttonVariants } from '../ui/button.ts';
	import { cn } from '#lib/utils.ts';
	import Pager from './Pager.svelte';

	type Page = components['schemas']['ItemsOutputBody'];

	// A library's films or shows: a title search, filter chips and a poster
	// grid with an "In a proposal" badge, a page at a time.
	let {
		libraryId,
		mediaType = 'movie',
		query,
		page
	}: { libraryId: string; mediaType?: string; query: BrowseQuery; page: Page } = $props();

	const words = $derived(nouns(mediaType));

	const base = $derived(resolve(`libraries/${libraryId}`));
	const items = $derived(page.items ?? []);
	let open = $state(false);
	let draft = $state<Partial<BrowseQuery>>({});
	const chips = $derived(filterChips(base, query));
	const count = $derived(chips.filter((c) => c.current).length);
	const first = $derived(page.total === 0 ? 0 : page.offset + 1);
	const last = $derived(page.offset + items.length);
	const at = (offset: number) => browseHref(base, { ...query, offset: Math.max(0, offset) });
</script>

<!-- eslint-disable svelte/no-navigation-without-resolve -- links built from the resolved library path -->
<div class="mb-4 flex flex-wrap items-center gap-3">
	<form method="GET" action={base} role="search" class="flex w-full max-w-md gap-2">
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

	<nav aria-label="Filters" class="flex flex-wrap items-center gap-2 text-sm">
		<Button
			variant="outline"
			class="h-10 rounded-full"
			aria-haspopup="dialog"
			onclick={() => {
				draft = { ...query, offset: 0 };
				open = true;
			}}
		>
			<svg aria-hidden="true" class="size-4 fill-none stroke-current stroke-2" viewBox="0 0 20 20">
				<path d="M2 6h3m4 0h9M2 14h9m4 0h3" />
				<circle cx="7" cy="6" r="2" /><circle cx="13" cy="14" r="2" />
			</svg>
			{count ? `Filters (${count})` : 'Filters'}
		</Button>
		{#each chips as chip (chip.href)}
			<a
				href={chip.href}
				aria-label={chip.current ? `Remove ${chip.label}` : undefined}
				aria-current={chip.current ? 'true' : undefined}
				class="inline-flex min-h-10 items-center gap-2 rounded-full border px-3 wrap-anywhere hover:bg-raised aria-[current]:bg-fg aria-[current]:font-medium aria-[current]:text-bg"
			>
				{chip.label}
				{#if chip.current}<span aria-hidden="true" class="text-lg">×</span>{/if}
			</a>
		{/each}
		{#if count}
			<a href={browseHref(base, { q: query.q })} class="px-1 py-2 underline">Clear filters</a>
		{/if}
	</nav>
</div>

<Sheet bind:open title={`Filter ${words.many}`}>
	<Field label="Collection status">
		<Dropdown
			label="Collection status"
			class="h-11"
			value={draft.collection ?? ''}
			options={[
				{ value: '', label: `All ${words.many}` },
				{ value: 'in', label: 'In a collection' },
				{ value: 'none', label: 'Not in a collection' }
			]}
			onpick={(v) => (draft.collection = v as BrowseQuery['collection'])}
		/>
	</Field>
	<Field label="Decade">
		<Dropdown
			label="Decade"
			class="h-11"
			value={String(draft.decade ?? 0)}
			options={[
				{ value: '0', label: 'All decades' },
				...(page.filters?.decades ?? []).map((d) => ({ value: String(d), label: `${d}s` }))
			]}
			onpick={(v) => (draft.decade = Number(v))}
		/>
	</Field>
	<Field label="Genre">
		<Dropdown
			label="Genre"
			class="h-11"
			value={draft.genre ?? ''}
			options={[
				{ value: '', label: 'All genres' },
				...(page.filters?.genres ?? []).map((g) => ({ value: g, label: g }))
			]}
			onpick={(v) => (draft.genre = v)}
		/>
	</Field>
	<div class="mt-2 flex gap-2">
		<Button
			class="h-11"
			variant="outline"
			onclick={() => (draft = { q: query.q, collection: '', decade: 0, genre: '' })}
		>
			Reset
		</Button>
		<a
			class={cn(buttonVariants(), 'h-11 flex-1')}
			href={browseHref(base, draft)}
			onclick={() => (open = false)}
		>
			Apply filters
		</a>
	</div>
</Sheet>

<div class="flex flex-col gap-4">
	<div class="flex flex-wrap items-center gap-3 text-sm has-[p:empty]:hidden">
		<p role="status" aria-label="Results" class="font-medium wrap-anywhere">
			{#if query.q || count}
				{countOf(page.total, mediaType)}{query.q ? ` matching “${query.q}”` : ''}
			{/if}
		</p>
		{#if query.q}
			<a href={browseHref(base, { ...query, q: '', offset: 0 })} class="underline">Clear search</a>
		{/if}
	</div>
	<!-- eslint-enable svelte/no-navigation-without-resolve -->

	{#if items.length === 0}
		<EmptyState
			title={query.q
				? `No titles match “${query.q}”.`
				: count
					? `No ${words.many} match this filter.`
					: `This library has no ${words.many} yet.`}
		/>
	{:else}
		<PosterGrid
			{items}
			label={capitalized(words.many)}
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
