<script lang="ts">
	import Poster from './Poster.svelte';

	// The preview for any group of films: up to `max` posters fanned out and
	// overlapping. Every stack of one `max` and `size` is the same width, so
	// the text beside it lines up row to row; the count of films belongs in
	// that text, and only screen readers hear "and N more".
	type Film = { id: string; title: string };

	let {
		items,
		max = 4,
		total,
		size = 'md'
	}: {
		items: Film[];
		max?: number;
		/** How many films the group has, when items holds only its first few. */
		total?: number;
		/** A gallery fan fills its card. Other stacks have a fixed width per size. */
		size?: 'sm' | 'md' | 'lg' | 'xl' | 'gallery';
	} = $props();
	const widths = {
		sm: 'w-8 not-first:-ml-5',
		md: 'w-12 not-first:-ml-5 sm:w-14 sm:not-first:-ml-6',
		lg: 'w-14 not-first:-ml-5 sm:w-20 sm:not-first:-ml-7',
		xl: 'w-20 not-first:-ml-7 sm:w-28 sm:not-first:-ml-10',
		gallery: 'w-[42%] not-first:-ml-[17%]'
	};
	const frames = {
		sm: 'w-8',
		md: 'w-12 sm:w-14',
		lg: 'w-14 sm:w-20',
		xl: 'w-20 sm:w-28',
		gallery: 'w-[42%]'
	};
	const sizes = {
		sm: '2rem',
		md: '3.5rem',
		lg: '5rem',
		xl: '7rem',
		gallery: '(min-width: 1024px) 10vw, (min-width: 768px) 13vw, 20vw'
	};
	const gallery = $derived(size === 'gallery');
	const width = $derived(widths[size]);

	const shown = $derived(items.slice(0, max));
	const rest = $derived(Math.max(0, (total ?? items.length) - shown.length));
	// Empty slots that keep the width of `max` posters (the empty frame takes one).
	const spare = $derived(Array.from({ length: Math.max(0, max - Math.max(shown.length, 1)) }));

	const label = $derived.by(() => {
		if (items.length === 0) return 'No titles';
		const names = shown.map((f) => f.title);
		if (rest > 0) return `${names.join(', ')} and ${rest} more`;
		if (names.length === 1) return names[0];
		return `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`;
	});

	// Each poster leans a little more than the last, around the middle one.
	const tilt = (i: number) => (i - (shown.length - 1) / 2) * (gallery ? 7 : 4);
</script>

<div
	role="img"
	aria-label={label}
	class={['flex items-end py-1', gallery ? 'w-full justify-center' : 'pl-1']}
>
	{#each shown as film, i (film.id)}
		<div
			class={['shrink-0 rounded-md shadow-lg ring-2 ring-surface', width]}
			style:transform={`rotate(${tilt(i)}deg)`}
			style:z-index={gallery && i === 1 ? shown.length + 1 : shown.length - i}
		>
			<Poster itemId={film.id} title={film.title} sizes={sizes[size]} />
		</div>
	{:else}
		<div class={['aspect-[2/3] rounded-md border border-dashed border-border', frames[size]]}></div>
	{/each}
	{#each spare, i (i)}
		<div aria-hidden="true" class={['shrink-0', width]}></div>
	{/each}
</div>
