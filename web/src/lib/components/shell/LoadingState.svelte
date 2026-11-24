<script lang="ts">
	let { label = 'Loading…' }: { label?: string } = $props();
</script>

<div role="status" class="flex items-center gap-3 py-12 text-sm text-muted-fg">
	<span class="size-4 animate-spin rounded-full border-2 border-current border-t-transparent"
	></span>
	{label}
</div>
