<script lang="ts">
	import { SvelteURLSearchParams } from 'svelte/reactivity';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import {
		collectionsHref,
		countLine,
		filterCollections,
		kindOptions,
		type AdoptableRow,
		type CollectionRow,
		type KindFilter
	} from '#lib/outputs/collections.ts';
	import { libraryNames } from '#lib/library/names.ts';
	import { nouns } from '#lib/library/nouns.ts';
	import EmptyState from '../shell/EmptyState.svelte';
	import PageHeader from '../shell/PageHeader.svelte';
	import { buttonVariants } from '../ui/button.ts';
	import FilterChoices from '../ui/FilterChoices.svelte';
	import Input from '../ui/Input.svelte';
	import LibraryPicker from '../ui/LibraryPicker.svelte';
	import CollectionCard from './CollectionCard.svelte';
	import OutputAdopt from './OutputAdopt.svelte';

	// One set of filters for the managed cards and those made in Plex.
	let {
		outputs,
		adoptable = [],
		libraries,
		library = ''
	}: {
		outputs: CollectionRow[];
		adoptable?: AdoptableRow[];
		/** Offer a filter only when there are multiple libraries. */
		libraries: { id: string; title: string; serverName?: string; mediaType?: string }[];
		/** The library the page shows, or '' for every library. */
		library?: string;
	} = $props();

	let kind = $state<KindFilter>('');
	let q = $state('');

	const search = $derived(kind ? `Find a ${kind}` : 'Search titles');
	const chatQuery = $derived.by(() => {
		const params = new SvelteURLSearchParams();
		if (library) params.set('library', library);
		if (kind) params.set('prompt', `Make a ${kind} of `);
		return params.toString();
	});
	const browse = $derived(library || (libraries.length === 1 && libraries[0].id));
	// What the picked library holds: Browse shows in a TV library. Across
	// libraries the button browses films.
	const picked = $derived(libraries.find((l) => l.id === browse)?.mediaType);

	function pickLibrary(id: string) {
		void goto(resolve(collectionsHref('collections', id)), { reset: false });
	}

	function clearFilters() {
		q = '';
		kind = '';
		if (library) pickLibrary('');
	}

	// With libraries on two or more servers a name says the server too.
	const names = $derived(libraryNames(libraries));
	const filter = $derived({ library, kind, q });
	const named = <T extends CollectionRow | AdoptableRow>(o: T) => ({
		...o,
		libraryTitle: names.get(o.libraryId) ?? o.libraryTitle
	});
	const shown = $derived(filterCollections(outputs, filter).map(named));
	const made = $derived(filterCollections(adoptable, filter).map(named));
	const showLibrary = $derived(library === '' && libraries.length > 1);
</script>

<PageHeader title="Collections">
	{#snippet actions()}
		{#if libraries.length}
			<a
				href={browse ? resolve(`libraries/${browse}`) : '#browse-heading'}
				class={buttonVariants({ variant: 'outline' })}
			>
				Browse {nouns(picked).many}
			</a>
		{/if}
		<a href={resolve(chatQuery ? `chat?${chatQuery}` : 'chat')} class={buttonVariants()}>
			{kind ? `Ask for a ${kind}` : 'Ask in Chat'}
		</a>
	{/snippet}
</PageHeader>
{#if !outputs.length && !adoptable.length}
	<EmptyState title="Nothing in Plex yet">
		Collections and playlists you add to Plex from
		<a href={resolve('review')} class="underline">Review</a> appear here.
	</EmptyState>
{:else}
	<div class="flex flex-col gap-4">
		<div class="flex flex-col gap-3 md:flex-row md:items-center md:justify-between">
			<FilterChoices label="Kind" options={kindOptions} value={kind} onpick={(v) => (kind = v)} />
			<div class="flex min-w-0 items-center gap-2 md:gap-3">
				{#if libraries.length > 1}
					<LibraryPicker
						{libraries}
						value={library}
						label="Library"
						all="All libraries"
						class="h-10 flex-1 md:w-56 md:flex-none"
						onpick={pickLibrary}
					/>
				{/if}
				<div class="relative min-w-0 flex-1 md:w-72 md:flex-initial">
					<svg
						aria-hidden="true"
						class="pointer-events-none absolute top-3 left-3 size-4 fill-none stroke-current stroke-2 text-muted-fg"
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
						class="h-10 pl-9"
					/>
				</div>
			</div>
		</div>
		<p class="text-sm text-pretty wrap-anywhere text-muted-fg" aria-live="polite">
			{#if library}{names.get(library)} ·
			{/if}
			{#if shown.length || !made.length}
				<span>{countLine(shown, kind)}</span>
				{#if made.length}
					managed <span class="hidden sm:inline">·</span>
				{/if}
			{/if}
			{#if made.length}
				<span class={[shown.length && 'block sm:inline', 'whitespace-nowrap']}>
					{made.length} made in Plex
				</span>
			{/if}
		</p>
		{#if !shown.length && !made.length}
			<EmptyState title="Nothing matches">
				<p>Try another library, kind or title.</p>
				<button
					type="button"
					class={buttonVariants({ variant: 'secondary', class: 'mt-4' })}
					onclick={clearFilters}
				>
					Clear filters
				</button>
			</EmptyState>
		{:else if shown.length}
			<ul
				aria-label="Collections and playlists"
				class="grid grid-cols-2 gap-3 sm:grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] sm:gap-5"
			>
				{#each shown as output (output.id)}
					<li class="flex min-w-0 flex-col *:flex-1">
						<CollectionCard {output} {showLibrary} />
					</li>
				{/each}
			</ul>
		{/if}
		<OutputAdopt adoptable={made} {showLibrary} />
	</div>
{/if}
