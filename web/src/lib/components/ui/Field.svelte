<script lang="ts">
	import type { Snippet } from 'svelte';

	let { label, hint, children }: { label: string; hint?: string; children: Snippet } = $props();
</script>

<!-- A labelled form control: the label wraps the control, so it names it. -->
<div class="flex flex-col gap-1 text-sm">
	<label class="flex flex-col gap-1">
		<span class="font-medium">{label}</span>
		{@render children()}
	</label>
	{#if hint}<span class="text-xs text-muted-fg">{hint}</span>{/if}
</div>
