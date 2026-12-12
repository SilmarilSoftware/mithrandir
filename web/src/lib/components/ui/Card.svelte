<script lang="ts">
	import type { Snippet } from 'svelte';
	import { cn } from '#lib/utils.ts';

	let {
		title,
		description,
		class: className,
		children,
		footer
	}: {
		title?: string;
		description?: string;
		class?: string;
		children: Snippet;
		footer?: Snippet;
	} = $props();
</script>

<section class={cn('flex flex-col gap-4 rounded-lg border bg-surface p-5 shadow-xs', className)}>
	{#if title || description}
		<header class="flex flex-col gap-1">
			{#if title}<h3 class="font-semibold">{title}</h3>{/if}
			{#if description}<p class="text-sm text-muted-fg">{description}</p>{/if}
		</header>
	{/if}
	{@render children()}
	{#if footer}<footer class="flex justify-end gap-2">{@render footer()}</footer>{/if}
</section>
