<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '$lib/api/schema';

	type Page = components['schemas']['ItemsOutputBody'];

	let { libraryId, q, page }: { libraryId: string; q: string; page: Page } = $props();

	const base = $derived(resolve(`/libraries/${libraryId}`));
	const first = $derived(page.total === 0 ? 0 : page.offset + 1);
	const last = $derived(page.offset + (page.items ?? []).length);

	function at(offset: number) {
		const search = q ? `&q=${encodeURIComponent(q)}` : '';
		return `${base}?offset=${Math.max(0, offset)}${search}`;
	}
</script>

<form method="GET" action={base} role="search" class="flex gap-2">
	<input
		type="search"
		name="q"
		value={q}
		aria-label="Search titles"
		placeholder="Search titles"
		class="min-w-0 flex-1 rounded border border-neutral-300 px-3 py-1"
	/>
	<button
		type="submit"
		class="rounded border border-neutral-300 px-3 py-1 text-sm hover:bg-neutral-100"
	>
		Search
	</button>
</form>

{#if (page.items ?? []).length === 0}
	<p class="text-neutral-600">
		{q ? `No titles match “${q}”.` : 'This library has no movies yet.'}
	</p>
{:else}
	<ul class="flex flex-col divide-y divide-neutral-200 rounded border border-neutral-200">
		{#each page.items ?? [] as item (item.id)}
			<li class="px-4 py-2">
				<a href={resolve(`/libraries/${libraryId}/items/${item.id}`)} class="hover:underline">
					{item.title}{#if item.year}&nbsp;<span class="text-neutral-600">({item.year})</span>{/if}
				</a>
			</li>
		{/each}
	</ul>
	<nav aria-label="Pages" class="flex items-center gap-3 text-sm">
		<span class="flex-1 text-neutral-600">{first}–{last} of {page.total}</span>
		{#if page.offset > 0}
			<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- at() builds on a resolved path -->
			<a href={at(page.offset - page.limit)} class="underline">Previous</a>
		{/if}
		{#if last < page.total}
			<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- at() builds on a resolved path -->
			<a href={at(page.offset + page.limit)} class="underline">Next</a>
		{/if}
	</nav>
{/if}
