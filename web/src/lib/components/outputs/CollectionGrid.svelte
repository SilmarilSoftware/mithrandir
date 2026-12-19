<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';
	import { libraryNames } from '#lib/library/names.ts';
	import {
		collectionsHref,
		countKinds,
		countLine,
		filterCollections,
		sortCollections,
		sortOptions,
		type AdoptableRow,
		type CollectionRow,
		type CollectionSort,
		type KindFilter
	} from '#lib/outputs/collections.ts';
	import BrowseMedia from '../library/BrowseMedia.svelte';
	import EmptyState from '../shell/EmptyState.svelte';
	import PageHeader from '../shell/PageHeader.svelte';
	import Button from '../ui/Button.svelte';
	import Dropdown from '../ui/Dropdown.svelte';
	import FilterChoices from '../ui/FilterChoices.svelte';
	import Input from '../ui/Input.svelte';
	import LibraryPicker from '../ui/LibraryPicker.svelte';
	import CollectionResults from './CollectionResults.svelte';
	import OutputAdopt from './OutputAdopt.svelte';

	let {
		outputs,
		adoptable = [],
		libraries,
		library = '',
		plexUnavailable = false
	}: {
		outputs: CollectionRow[];
		adoptable?: AdoptableRow[];
		libraries: components['schemas']['Library'][];
		library?: string;
		plexUnavailable?: boolean;
	} = $props();

	let kind = $state<KindFilter>('');
	let q = $state('');
	let source = $state('');
	let auto = $state('');
	let expanded = $state(false);
	let sort = $state<CollectionSort>('title');
	let list = $state(false);

	const search = $derived(kind ? `Find a ${kind}` : 'Search titles');
	const active = $derived(Number(!!source) + Number(!!auto));
	const sources = [
		{ value: '', label: 'All sources' },
		{ value: 'managed', label: 'Managed' },
		{ value: 'plex', label: 'Made in Plex' }
	];
	const automatic = [
		{ value: '', label: 'Any status' },
		{ value: 'on', label: 'On' },
		{ value: 'off', label: 'Off' }
	];

	function pickLibrary(id: string) {
		void goto(resolve(collectionsHref('collections', id)), { reset: false });
	}

	function pickSource(value: string) {
		source = value;
		if (value === 'plex') auto = '';
	}

	function clearFilters() {
		q = '';
		kind = '';
		source = '';
		auto = '';
		if (library) pickLibrary('');
	}

	// Count matches across both sources before narrowing to one kind.
	// Only managed collections support auto-add.
	const filter = $derived({ library, q, kind: '' as const });
	const managed = $derived(
		source === 'plex'
			? []
			: filterCollections(outputs, filter).filter(
					(o) => !auto || (o.kind === 'collection' && o.autoApply === (auto === 'on'))
				)
	);
	const available = $derived(
		source === 'managed' || auto ? [] : filterCollections(adoptable, filter)
	);
	const tabs = $derived(countKinds([...managed, ...available]));
	const names = $derived(libraryNames(libraries));
	const showLibrary = $derived(!library && libraries.length > 1);

	function results<T extends CollectionRow | AdoptableRow>(rows: T[]) {
		const selected = kind ? rows.filter((o) => o.kind === kind) : rows;
		return sortCollections(selected, sort).map((o) => ({
			...o,
			libraryTitle: names.get(o.libraryId) ?? o.libraryTitle
		}));
	}

	const shown = $derived(results(managed));
	const made = $derived(results(available));
</script>

<PageHeader title="Collections" compact>
	{#snippet actions()}
		<BrowseMedia {libraries} />
	{/snippet}
</PageHeader>

{#if plexUnavailable}
	<p role="alert" class="mb-4 text-sm text-danger">
		Could not load Made in Plex. Reload the page to try again.
	</p>
{/if}

{#if !outputs.length && !adoptable.length}
	{#if !plexUnavailable}
		<EmptyState title="Nothing in Plex yet">
			Collections and playlists you add to Plex from
			<a href={resolve('review')} class="underline">Review</a> appear here.
		</EmptyState>
	{/if}
{:else}
	<div class="flex flex-col gap-5">
		<div class="border-b">
			<FilterChoices label="Kind" options={tabs} value={kind} onpick={(v) => (kind = v)} />
		</div>
		<div
			class={[
				'grid gap-2 lg:flex lg:gap-3',
				libraries.length > 1
					? 'grid-cols-[minmax(0,1fr)_auto] sm:grid-cols-[minmax(0,1fr)_auto_10rem_auto]'
					: 'grid-cols-[auto_minmax(0,1fr)_auto]'
			]}
		>
			<div class="relative col-span-full min-w-0 lg:flex-1">
				<svg
					aria-hidden="true"
					class="pointer-events-none absolute top-3.5 left-3.5 size-4 fill-none stroke-current stroke-2 text-muted-fg"
					viewBox="0 0 24 24"
					stroke-linecap="round"
				>
					<circle cx="10" cy="10" r="7" />
					<path d="m15 15 6 6" />
				</svg>
				<Input
					type="search"
					bind:value={q}
					aria-label={search}
					placeholder={search}
					class="h-11 pl-10"
				/>
			</div>
			{#if libraries.length > 1}
				<LibraryPicker
					{libraries}
					value={library}
					label="Library"
					all="All libraries"
					class="h-11 lg:w-52"
					onpick={pickLibrary}
				/>
			{/if}
			<Button
				variant="outline"
				aria-expanded={expanded}
				aria-controls="collection-filters"
				class="h-11 px-3 aria-expanded:bg-raised sm:px-4"
				onclick={() => (expanded = !expanded)}
			>
				<svg
					aria-hidden="true"
					viewBox="0 0 24 24"
					class="size-4 fill-none stroke-current stroke-2"
					stroke-linecap="round"
				>
					<path d="M3 7h3m6 0h9M3 17h9m6 0h3" />
					<circle cx="9" cy="7" r="3" />
					<circle cx="15" cy="17" r="3" />
				</svg>
				Filters
				{#if active}
					<span class="rounded-full bg-accent px-1.5 text-xs text-accent-fg">{active}</span>
				{/if}
			</Button>
			<Dropdown
				label="Sort by"
				options={sortOptions}
				value={sort}
				onpick={(value) => (sort = value as CollectionSort)}
				class="h-11 lg:w-40"
			/>
			<div
				role="group"
				aria-label="View"
				class="flex justify-self-end rounded-md border bg-surface"
			>
				{#each [false, true] as rows (rows)}
					<button
						type="button"
						aria-label={rows ? 'List view' : 'Grid view'}
						aria-pressed={list === rows}
						class="grid h-10.5 w-11 place-items-center text-muted-fg first:rounded-l-md last:rounded-r-md hover:bg-raised aria-pressed:bg-accent/15 aria-pressed:text-accent"
						onclick={() => (list = rows)}
					>
						<svg
							aria-hidden="true"
							viewBox="0 0 24 24"
							class="size-5 fill-none stroke-current stroke-2"
							stroke-linejoin="round"
							stroke-linecap="round"
						>
							{#if rows}
								<path d="M3 5h1m5 0h12M3 12h1m5 0h12M3 19h1m5 0h12" />
							{:else}
								<path d="M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z" />
							{/if}
						</svg>
					</button>
				{/each}
			</div>
		</div>
		<div
			id="collection-filters"
			hidden={!expanded}
			class={['grid-cols-2 items-end gap-3', expanded ? 'grid sm:flex' : 'hidden']}
		>
			<div class="min-w-0 sm:w-48">
				<p class="mb-1 text-sm font-medium">Source</p>
				<Dropdown label="Source" value={source} options={sources} onpick={pickSource} />
			</div>
			<div class="min-w-0 sm:w-44">
				<p class="mb-1 text-sm font-medium">Auto-add</p>
				<Dropdown
					label="Auto-add"
					value={auto}
					options={automatic}
					disabled={source === 'plex'}
					onpick={(value) => (auto = value)}
				/>
			</div>
			<Button variant="ghost" onclick={clearFilters}>Clear filters</Button>
		</div>
		<p class="sr-only" aria-live="polite">
			{#if library}{names.get(library)} ·{/if}
			{#if shown.length || !made.length}
				<span>{countLine(shown, kind)}</span>
				{#if made.length}managed ·{/if}
			{/if}
			{#if made.length}<span>{made.length} made in Plex</span>{/if}
		</p>
		{#if !shown.length && !made.length}
			<EmptyState title="Nothing matches">
				<p>Try a different title or change your filters.</p>
				{#if !expanded}
					<Button variant="secondary" class="mt-4" onclick={clearFilters}>Clear filters</Button>
				{/if}
			</EmptyState>
		{:else if shown.length}
			<CollectionResults
				outputs={shown}
				{showLibrary}
				{list}
				{sort}
				onsort={(value) => (sort = value)}
			/>
		{/if}
		<OutputAdopt adoptable={made} {showLibrary} {list} />
	</div>
{/if}
