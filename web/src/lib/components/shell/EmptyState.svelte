<script lang="ts">
	import type { Snippet } from 'svelte';

	let { title, children }: { title: string; children?: Snippet } = $props();
</script>

<div
	class="flex flex-col items-center gap-2 rounded-lg border border-dashed px-6 py-12 text-center"
>
	<p class="font-medium">{title}</p>
	{#if children}<div class="text-sm text-muted-fg">{@render children()}</div>{/if}
</div>
