<script lang="ts">
	let {
		first,
		last,
		total,
		previous,
		next
	}: {
		/** The 1-based position of the first and last row shown. */
		first: number;
		last: number;
		total: number;
		/** Resolved links to the neighbouring pages, or empty when there is none. */
		previous: string;
		next: string;
	} = $props();

	const link = 'rounded-md border bg-surface px-3 py-1.5 hover:bg-muted';
</script>

<!-- Callers pass hrefs already built with resolve(). -->
<!-- eslint-disable svelte/no-navigation-without-resolve -->
<nav aria-label="Pages" class="flex items-center gap-2 text-sm">
	<span class="flex-1 text-muted-fg">{first}–{last} of {total}</span>
	{#if previous}<a href={previous} class={link}>Previous</a>{/if}
	{#if next}<a href={next} class={link}>Next</a>{/if}
</nav>
<!-- eslint-enable svelte/no-navigation-without-resolve -->
