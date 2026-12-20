<script lang="ts" module>
	export type Film = {
		id: string;
		title: string;
		year?: number;
		directors?: string[] | null;
		/** A show's seasons, shown in place of directors. */
		seasons?: number;
	};
</script>

<script lang="ts" generics="F extends Film">
	import type { Snippet } from 'svelte';
	import { counted } from '#lib/library/nouns.ts';
	import Poster from './Poster.svelte';

	// A responsive grid of films or shows: the poster, then title, year and
	// directors, or a show's seasons, under it. Columns fill the width, two at
	// 390px, more on wider screens.
	let {
		items,
		label = 'Titles',
		href,
		badge,
		extra
	}: {
		items: F[];
		/** The list's accessible name. */
		label?: string;
		/** Where each film links to, built with resolve(); no links when left out. */
		href?: (film: F) => string;
		/** A label laid over a film's poster, such as "In a proposal". */
		badge?: Snippet<[F]>;
		/** Per-film extras under the details, such as a remove button. */
		extra?: Snippet<[F]>;
	} = $props();

	// The line under a title: its year, then a show's seasons or a film's directors.
	const line = (film: F) =>
		[film.year || '', film.seasons ? counted(film.seasons, 'season') : film.directors?.join(', ')]
			.filter(Boolean)
			.join(' · ');
</script>

<ul aria-label={label} class="grid grid-cols-[repeat(auto-fill,minmax(9rem,1fr))] gap-x-4 gap-y-6">
	{#each items as film (film.id)}
		<li aria-label={film.title} class="flex min-w-0 flex-col gap-2">
			{#snippet details()}
				<div class="relative">
					<Poster itemId={film.id} title={film.title} sizes="(min-width: 640px) 12rem, 45vw" />
					{#if badge}
						<div class="absolute top-2 left-2">{@render badge(film)}</div>
					{/if}
				</div>
				<div class="flex min-w-0 flex-col gap-0.5">
					<span class="truncate text-sm font-medium" title={film.title}>{film.title}</span>
					{#if line(film)}
						<span class="truncate text-xs text-muted-fg">{line(film)}</span>
					{/if}
				</div>
			{/snippet}
			{#if href}
				<!-- eslint-disable svelte/no-navigation-without-resolve -- callers pass resolved hrefs -->
				<a
					href={href(film)}
					class="flex flex-col gap-2 rounded-md focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
				>
					{@render details()}
				</a>
				<!-- eslint-enable svelte/no-navigation-without-resolve -->
			{:else}
				{@render details()}
			{/if}
			{#if extra}
				{@render extra(film)}
			{/if}
		</li>
	{/each}
</ul>
