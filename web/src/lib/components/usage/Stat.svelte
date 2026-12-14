<script lang="ts">
	// One number on the usage page, with what it counts and an optional
	// line about it. Goes in a <dl>.
	let { label, value, note }: { label: string; value: string; note?: string } = $props();
</script>

<div class="flex flex-col gap-1 rounded-lg border bg-surface p-4">
	<dt class="text-sm text-muted-fg">{label}</dt>
	<dd class="font-display text-2xl font-semibold">{value}</dd>
	{#if note}<dd class="text-xs text-muted-fg">{note}</dd>{/if}
</div>
