<script lang="ts">
	import type { Chip } from '#lib/library/browse.ts';
	import { cn } from '#lib/utils.ts';

	// A row of pill links that filter a page; the current one is filled. On a
	// phone the row scrolls sideways instead of wrapping.
	let { chips, label = 'Filters' }: { chips: Chip[]; label?: string } = $props();
</script>

<!-- Callers pass hrefs already built with resolve(). -->
<!-- eslint-disable svelte/no-navigation-without-resolve -->
<nav
	aria-label={label}
	class="-mx-4 flex gap-2 overflow-x-auto px-4 pb-1 sm:mx-0 sm:flex-wrap sm:px-0"
>
	{#each chips as chip (chip.href)}
		<a
			href={chip.href}
			aria-current={chip.current ? 'true' : undefined}
			class={cn(
				'shrink-0 rounded-full border px-4 py-1.5 text-sm whitespace-nowrap',
				chip.current
					? 'border-fg bg-fg font-semibold text-bg'
					: 'text-muted-fg hover:bg-raised hover:text-fg'
			)}
		>
			{chip.label}
		</a>
	{/each}
</nav>
<!-- eslint-enable svelte/no-navigation-without-resolve -->
