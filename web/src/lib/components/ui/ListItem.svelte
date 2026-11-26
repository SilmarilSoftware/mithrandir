<script lang="ts">
	import type { Snippet } from 'svelte';

	let { label, children, actions }: { label: string; children: Snippet; actions?: Snippet } =
		$props();
</script>

<li aria-label={label} class="flex flex-wrap items-center gap-3 px-4 py-3">
	<div class="flex min-w-0 flex-1 basis-48 flex-col gap-0.5">{@render children()}</div>
	{#if actions}<div class="flex items-center gap-2">{@render actions()}</div>{/if}
</li>
