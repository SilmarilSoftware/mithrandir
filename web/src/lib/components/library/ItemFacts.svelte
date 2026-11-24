<script lang="ts">
	import type { components } from '$lib/api/schema';

	let { item }: { item: components['schemas']['ItemDetail'] } = $props();

	const facts = $derived(
		[
			{ label: 'Directors', values: item.directors },
			{ label: 'Genres', values: item.genres },
			{ label: 'Cast', values: item.cast },
			{ label: 'Collections', values: item.collections },
			{ label: 'External IDs', values: item.guids }
		].filter((f) => f.values && f.values.length > 0)
	);
</script>

{#if facts.length > 0}
	<dl class="grid gap-x-6 gap-y-3 rounded-lg border bg-surface p-5 sm:grid-cols-[max-content_1fr]">
		{#each facts as fact (fact.label)}
			<dt class="text-sm font-medium text-muted-fg">{fact.label}</dt>
			<dd class="min-w-0 break-words">{fact.values?.join(', ')}</dd>
		{/each}
	</dl>
{/if}
