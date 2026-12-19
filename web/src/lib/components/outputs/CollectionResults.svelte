<script lang="ts">
	import { resolve } from '$app/paths';
	import { countOf } from '#lib/library/nouns.ts';
	import {
		collectionMeta,
		type CollectionRow,
		type CollectionSort
	} from '#lib/outputs/collections.ts';
	import { kindLabel } from '#lib/outputs/drift.ts';
	import PosterStack from '../poster/PosterStack.svelte';
	import CollectionCard from './CollectionCard.svelte';

	let {
		outputs,
		showLibrary = false,
		list = false,
		sort,
		onsort
	}: {
		outputs: CollectionRow[];
		showLibrary?: boolean;
		list?: boolean;
		sort: CollectionSort;
		onsort: (sort: CollectionSort) => void;
	} = $props();

	// The toolbar supplies the ordered rows. The headings change its sort as well.
	const byTitle = $derived(sort === 'title' || sort === 'title-desc');
	const ascending = $derived(sort === 'title' || sort === 'fewest');
	const order = $derived<'ascending' | 'descending'>(ascending ? 'ascending' : 'descending');
	const icons = {
		collection: 'M12 3 2 8l10 5 10-5zM2 12l10 5 10-5M2 16l10 5 10-5',
		playlist: 'M3 5h17M3 10h11M3 15h7M3 20h7M15 13v8l7-4z',
		next: 'm9 6 6 6-6 6'
	};
</script>

{#snippet icon(name: keyof typeof icons)}
	<svg
		aria-hidden="true"
		class="size-4 shrink-0"
		viewBox="0 0 24 24"
		fill="none"
		stroke="currentColor"
		stroke-width="1.8"
		stroke-linecap="round"
		stroke-linejoin="round"
	>
		<path d={icons[name]} />
	</svg>
{/snippet}

{#snippet heading(label: string, active: boolean, next: CollectionSort)}
	<button
		type="button"
		class={['flex min-h-11 items-center gap-1 hover:underline', active && 'text-accent']}
		onclick={() => onsort(next)}
	>
		{label}
		{#if active}
			<span aria-hidden="true">{ascending ? '↑' : '↓'}</span>
		{/if}
	</button>
{/snippet}

{#if list}
	<table aria-label="Collections and playlists" class="w-full table-fixed text-left text-sm">
		<thead>
			<tr class="border-b *:font-medium">
				<th scope="col" aria-sort={byTitle ? order : undefined}>
					{@render heading('Title', byTitle, sort === 'title' ? 'title-desc' : 'title')}
				</th>
				<th scope="col" class="hidden w-[17%] md:table-cell">Type</th>
				<th scope="col" class="hidden w-[16%] md:table-cell">Library</th>
				<th
					scope="col"
					class="hidden w-[13%] pr-2 md:table-cell"
					aria-sort={byTitle ? undefined : order}
				>
					{@render heading('Items', !byTitle, sort === 'most' ? 'fewest' : 'most')}
				</th>
				<th scope="col" class="w-20 md:w-[13%]">Auto-add</th>
			</tr>
		</thead>
		<tbody>
			{#each outputs as output (output.id)}
				<tr class="relative border-b focus-within:bg-surface hover:bg-surface">
					<td class="pr-3">
						<a
							href={resolve(`collections/${output.id}`)}
							aria-label={output.title}
							aria-describedby={`summary-${output.id}`}
							class="flex items-center gap-3 after:absolute after:inset-0 after:z-10 lg:gap-5"
						>
							<span
								aria-hidden="true"
								class="flex h-16 w-16 shrink-0 items-center justify-center lg:w-20"
							>
								<PosterStack
									items={output.posters ?? []}
									total={output.itemCount}
									max={3}
									size="sm"
								/>
							</span>
							<span class="min-w-0 py-2 wrap-anywhere">
								<span
									class="line-clamp-2 font-display text-base font-semibold tracking-tight lg:text-xl"
								>
									{output.title}
								</span>
								<span id={`summary-${output.id}`} class="text-xs text-muted-fg md:hidden">
									{collectionMeta(output, showLibrary)}
								</span>
							</span>
						</a>
					</td>
					<td class="hidden md:table-cell">
						<span class="flex items-center gap-2">
							{@render icon(output.kind)}
							{kindLabel[output.kind]}
						</span>
					</td>
					<td class="hidden pr-3 wrap-anywhere md:table-cell">{output.libraryTitle}</td>
					<td class="hidden tabular-nums md:table-cell">
						{countOf(output.itemCount, output.mediaType)}
					</td>
					<td>
						<span class="flex items-center justify-between">
							{#if output.kind === 'playlist'}
								<span aria-hidden="true" class="text-muted-fg">—</span>
								<span class="sr-only">Not available for playlists</span>
							{:else}
								<span class={['flex items-center gap-2', output.autoApply && 'text-accent']}>
									<span class="size-2 rounded-full bg-current"></span>
									{output.autoApply ? 'On' : 'Off'}
								</span>
							{/if}
							{@render icon('next')}
						</span>
					</td>
				</tr>
			{/each}
		</tbody>
	</table>
{:else}
	<ul
		aria-label="Collections and playlists"
		class="grid grid-cols-2 gap-x-4 gap-y-7 md:grid-cols-3 lg:grid-cols-4 lg:gap-x-6 lg:gap-y-9"
	>
		{#each outputs as output (output.id)}
			<li><CollectionCard {output} {showLibrary} /></li>
		{/each}
	</ul>
{/if}
