<script lang="ts">
	import { api, problemDetail } from '$lib/api/client';
	import type { components } from '$lib/api/schema';
	import Button from '../ui/Button.svelte';
	import Input from '../ui/Input.svelte';

	type Item = components['schemas']['ItemSummary'];

	let {
		libraryId,
		exclude,
		disabled = false,
		onadd
	}: {
		libraryId: string;
		exclude: string[];
		disabled?: boolean;
		onadd: (item: Item) => void;
	} = $props();

	let q = $state('');
	let results = $state<Item[] | null>(null);
	let failure = $state('');
	const fresh = $derived((results ?? []).filter((i) => !exclude.includes(i.id)));

	async function search(event: SubmitEvent) {
		event.preventDefault();
		const { data, error } = await api.GET('/api/v1/libraries/{id}/items', {
			params: { path: { id: libraryId }, query: { q: q.trim(), limit: 10 } }
		});
		failure = data ? '' : problemDetail(error, 'Search failed.');
		results = data?.items ?? [];
	}
</script>

<div class="flex flex-col gap-3">
	<form role="search" aria-label="Add titles" class="flex gap-2" onsubmit={search}>
		<Input
			type="search"
			bind:value={q}
			aria-label="Search the library"
			placeholder="Find a title"
		/>
		<Button type="submit" variant="outline" {disabled}>Search</Button>
	</form>
	{#if failure}
		<p role="alert" class="text-sm text-danger">{failure}</p>
	{:else if results}
		{#if fresh.length === 0}
			<p class="text-sm text-muted-fg">No titles to add.</p>
		{:else}
			<ul aria-label="Search results" class="flex flex-col divide-y rounded-md border">
				{#each fresh as item (item.id)}
					<li class="flex items-center gap-3 px-3 py-2 text-sm">
						<span class="min-w-0 flex-1 truncate">
							{item.title}{#if item.year}<span class="text-muted-fg"> ({item.year})</span>{/if}
						</span>
						<Button
							size="sm"
							variant="secondary"
							{disabled}
							aria-label={`Add ${item.title}`}
							onclick={() => onadd(item)}
						>
							Add
						</Button>
					</li>
				{/each}
			</ul>
		{/if}
	{/if}
</div>
