<script lang="ts">
	import type { Snippet } from 'svelte';

	let { title, description, actions }: { title: string; description?: string; actions?: Snippet } =
		$props();
</script>

<header class="mb-6 flex flex-wrap items-end gap-4">
	<div class="flex min-w-64 flex-1 flex-col gap-1">
		<h2 class="text-2xl font-semibold tracking-tight sm:text-3xl">{title}</h2>
		{#if description}<p class="text-muted-fg">{description}</p>{/if}
	</div>
	{#if actions}<div class="flex gap-2">{@render actions()}</div>{/if}
</header>
