<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '$lib/api/schema';
	import EmptyState from '../shell/EmptyState.svelte';
	import Button from '../ui/Button.svelte';
	import Input from '../ui/Input.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';
	import Pager from './Pager.svelte';

	type Page = components['schemas']['ItemsOutputBody'];

	let { libraryId, q, page }: { libraryId: string; q: string; page: Page } = $props();

	const base = $derived(resolve(`/libraries/${libraryId}`));
	const items = $derived(page.items ?? []);
	const first = $derived(page.total === 0 ? 0 : page.offset + 1);
	const last = $derived(page.offset + items.length);

	function at(offset: number) {
		const search = q ? `&q=${encodeURIComponent(q)}` : '';
		return `${base}?offset=${Math.max(0, offset)}${search}`;
	}
</script>

<div class="flex flex-col gap-4">
	<form method="GET" action={base} role="search" class="flex gap-2">
		<Input
			type="search"
			name="q"
			value={q}
			aria-label="Search titles"
			placeholder="Search titles"
		/>
		<Button type="submit" variant="outline">Search</Button>
	</form>

	{#if items.length === 0}
		<EmptyState title={q ? `No titles match “${q}”.` : 'This library has no movies yet.'} />
	{:else}
		<List label="Movies">
			{#each items as item (item.id)}
				<ListItem label={item.title}>
					<a href={resolve(`/libraries/${libraryId}/items/${item.id}`)} class="hover:underline">
						{item.title}{#if item.year}&nbsp;<span class="text-muted-fg">({item.year})</span>{/if}
					</a>
				</ListItem>
			{/each}
		</List>
		<Pager
			{first}
			{last}
			total={page.total}
			previous={page.offset > 0 ? at(page.offset - page.limit) : ''}
			next={last < page.total ? at(page.offset + page.limit) : ''}
		/>
	{/if}
</div>
