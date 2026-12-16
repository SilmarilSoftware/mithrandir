<script lang="ts">
	import { SvelteURLSearchParams } from 'svelte/reactivity';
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
	import { chatsIn, nouns } from '#lib/library/nouns.ts';
	import { cn } from '#lib/utils.ts';
	import FilterChips from '../library/FilterChips.svelte';
	import EmptyState from '../shell/EmptyState.svelte';
	import PageHeader from '../shell/PageHeader.svelte';
	import { buttonVariants } from '../ui/button.ts';
	import Input from '../ui/Input.svelte';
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
		/** The libraries the chips offer; with one or none the chips are hidden. */
		libraries: { id: string; title: string; serverName?: string; mediaType?: string }[];
		/** The library the page shows, or '' for every library. */
		library?: string;
	} = $props();

	let kind = $state<KindFilter>('');
	let q = $state('');

	const search = $derived(kind ? `Find a ${kind}` : 'Search collections and playlists');
	const chatQuery = $derived.by(() => {
		const params = new SvelteURLSearchParams();
		if (library) params.set('library', library);
		if (kind) params.set('prompt', `Make a ${kind} of `);
		return params.toString();
	});
	const browse = $derived(library || (libraries.length === 1 && libraries[0].id));
	// What the picked library holds: Browse shows in a TV library, which has
	// no chat yet. Across libraries the button browses films.
	const picked = $derived(libraries.find((l) => l.id === browse)?.mediaType);
	const base = resolve('collections');
	// With libraries on two or more servers a name says the server too.
	const names = $derived(libraryNames(libraries));
	const chips = $derived([
		{ label: 'All libraries', href: base, current: library === '' },
		...libraries.map((l) => ({
			label: names.get(l.id) ?? l.title,
			href: collectionsHref(base, l.id),
			current: l.id === library
		}))
	]);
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
		{#if chatsIn(picked)}
			<a href={resolve(chatQuery ? `chat?${chatQuery}` : 'chat')} class={buttonVariants()}>
				{kind ? `Ask for a ${kind}` : 'Ask in Chat'}
			</a>
		{/if}
	{/snippet}
</PageHeader>
{#if !outputs.length && !adoptable.length}
	<EmptyState title="Nothing in Plex yet">
		Collections and playlists you add to Plex from
		<a href={resolve('review')} class="underline">Review</a> appear here.
	</EmptyState>
{:else}
	<div class="flex flex-col gap-4">
		<div class="flex flex-col gap-3 lg:flex-row lg:items-center">
			{#if libraries.length > 1}
				<div class="min-w-0 lg:flex-1">
					<FilterChips {chips} label="Libraries" />
				</div>
			{/if}
			<div class="flex flex-wrap items-center gap-3 lg:ml-auto lg:flex-nowrap">
				<div
					role="group"
					aria-label="Kind"
					class="flex shrink-0 gap-0.5 rounded-full bg-raised p-1"
				>
					{#each kindOptions as option (option.value)}
						<button
							type="button"
							aria-pressed={kind === option.value}
							class={cn(
								'h-8 rounded-full px-3 text-sm sm:px-3.5',
								kind === option.value
									? 'bg-surface font-semibold text-fg shadow-sm'
									: 'text-muted-fg hover:text-fg'
							)}
							onclick={() => (kind = option.value)}
						>
							{option.label}
						</button>
					{/each}
				</div>
				<Input
					type="search"
					bind:value={q}
					aria-label={search}
					placeholder={search}
					class="h-10 min-w-64 flex-1 lg:w-72 lg:flex-none"
				/>
			</div>
		</div>
		<p class="text-sm text-muted-fg" aria-live="polite">
			{#if library}{names.get(library)} ·
			{/if}
			{#if shown.length || !made.length}
				<span>{countLine(shown, kind)}</span>
				{#if made.length}
					managed ·
				{/if}
			{/if}
			{#if made.length}{made.length} made in Plex{/if}
		</p>
		{#if !shown.length && !made.length}
			<EmptyState title="Nothing matches">Try another library, kind or title.</EmptyState>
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
