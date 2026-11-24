<script lang="ts">
	import type { Snippet } from 'svelte';

	let { label, children }: { label?: string; children: Snippet } = $props();
</script>

<!-- A bordered list of rows; each row is a ListItem. -->
<ul aria-label={label} class="divide-y overflow-hidden rounded-lg border bg-surface">
	{@render children()}
</ul>
