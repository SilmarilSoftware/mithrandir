<script lang="ts">
	import { resolve } from '$app/paths';
	import {
		collectionsHref,
		countLine,
		filterCollections,
		kindOptions,
		type CollectionRow,
		type KindFilter
	} from '#lib/outputs/collections.ts';
	import { libraryNames } from '#lib/library/names.ts';
	import { cn } from '#lib/utils.ts';
	import FilterChips from '../library/FilterChips.svelte';
	import EmptyState from '../shell/EmptyState.svelte';
	import Input from '../ui/Input.svelte';
	import CollectionCard from './CollectionCard.svelte';

	// The Collections tab's grid: library chips (links, so ?library= keeps the
	// choice), a Collections / Playlists / All switch and a title search over
	// every managed output the page loaded, then one card each.
	let {
		outputs,
		libraries,
		library = ''
	}: {
		outputs: CollectionRow[];
		/** The libraries the chips offer; with one or none the chips are hidden. */
		libraries: { id: string; title: string; serverName?: string }[];
		/** The library the page shows, or '' for every library. */
		library?: string;
	} = $props();

	let kind = $state<KindFilter>('');
	let q = $state('');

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
	const shown = $derived(
		filterCollections(outputs, { library, kind, q }).map((o) => ({
			...o,
			libraryTitle: names.get(o.libraryId) ?? o.libraryTitle
		}))
	);
	const showLibrary = $derived(library === '' && libraries.length > 1);
</script>

{#if outputs.length === 0}
	<EmptyState title="Nothing in Plex yet">
		Collections and playlists you add to Plex from
		<a href={resolve('review')} class="underline">Review</a> appear here.
		<a href={resolve('chat')} class="underline">Ask in Chat</a> for a new one.
	</EmptyState>
{:else}
	<div class="flex flex-col gap-4">
		<div class="flex flex-col gap-3 md:flex-row md:items-center">
			{#if libraries.length > 1}
				<div class="min-w-0 md:flex-1">
					<FilterChips {chips} label="Libraries" />
				</div>
			{/if}
			<div class="flex flex-wrap items-center gap-3 md:ml-auto md:flex-nowrap">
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
					aria-label="Find a collection"
					placeholder="Find a collection"
					class="h-10 min-w-48 flex-1 md:w-56 md:flex-none"
				/>
			</div>
		</div>
		<p class="text-sm text-muted-fg" aria-live="polite">{countLine(shown, kind)}</p>
		{#if shown.length === 0}
			<EmptyState title="Nothing matches">Try another library, kind or title.</EmptyState>
		{:else}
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
	</div>
{/if}
