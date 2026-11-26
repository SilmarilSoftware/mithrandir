<script lang="ts">
	import Poster from './Poster.svelte';

	// The preview for any group of films: up to `max` posters fanned out and
	// overlapping, then a count of the rest.
	type Film = { id: string; title: string };

	let { items, max = 4 }: { items: Film[]; max?: number } = $props();

	const shown = $derived(items.slice(0, max));
	const rest = $derived(items.length - shown.length);

	const label = $derived.by(() => {
		if (items.length === 0) return 'No films';
		const names = shown.map((f) => f.title);
		if (rest > 0) return `${names.join(', ')} and ${rest} more`;
		if (names.length === 1) return names[0];
		return `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`;
	});

	// Each poster leans a little more than the last, around the middle one.
	const tilt = (i: number) => (i - (shown.length - 1) / 2) * 4;
</script>

<div role="img" aria-label={label} class="flex items-end py-1 pl-1">
	{#each shown as film, i (film.id)}
		<div
			class="w-12 shrink-0 rounded-md shadow-lg ring-2 ring-surface not-first:-ml-5 sm:w-14 sm:not-first:-ml-6"
			style:transform={`rotate(${tilt(i)}deg)`}
			style:z-index={shown.length - i}
		>
			<Poster itemId={film.id} title={film.title} sizes="3.5rem" />
		</div>
	{:else}
		<div class="aspect-[2/3] w-12 rounded-md border border-dashed border-border sm:w-14"></div>
	{/each}
	{#if rest > 0}
		<span
			aria-hidden="true"
			class="ml-2 self-center rounded-full bg-raised px-2 py-0.5 text-xs font-medium text-muted-fg"
		>
			+{rest}
		</span>
	{/if}
</div>
