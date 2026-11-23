<script lang="ts">
	import { resolve } from '$app/paths';

	let { data } = $props();

	const facts = $derived(
		data.item
			? [
					['Directors', data.item.directors],
					['Genres', data.item.genres],
					['Cast', data.item.cast],
					['Collections', data.item.collections],
					['External IDs', data.item.guids]
				].filter(([, values]) => values && values.length > 0)
			: []
	);
</script>

<section class="mx-auto flex max-w-2xl flex-col gap-4">
	<a
		href={resolve(`/libraries/${data.libraryId}`)}
		class="text-sm text-neutral-600 hover:underline"
	>
		← Back to the library
	</a>
	{#if data.item}
		<h2 class="text-2xl font-semibold">
			{data.item.title}{#if data.item.year}&nbsp;<span class="text-neutral-600">
					({data.item.year})
				</span>{/if}
		</h2>
		<dl class="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-2">
			{#each facts as [label, values] (label)}
				<dt class="font-medium">{label}</dt>
				<dd>{(values as string[]).join(', ')}</dd>
			{/each}
		</dl>
	{:else}
		<p role="alert" class="text-red-700">{data.failure}</p>
	{/if}
</section>
