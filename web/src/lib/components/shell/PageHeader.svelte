<script lang="ts">
	import type { Snippet } from 'svelte';

	let {
		title,
		description,
		actions,
		compact = false
	}: {
		title: string;
		description?: string;
		actions?: Snippet;
		compact?: boolean;
	} = $props();
</script>

<header class={['flex flex-wrap gap-4', compact ? 'mb-3 items-center' : 'mb-6 items-end']}>
	<div class={['flex flex-1 flex-col gap-1', compact ? 'min-w-fit' : 'min-w-64']}>
		<h2 class="text-2xl font-semibold tracking-tight sm:text-3xl">{title}</h2>
		{#if description}<p class="text-muted-fg">{description}</p>{/if}
	</div>
	{#if actions}<div class="flex gap-2">{@render actions()}</div>{/if}
</header>
