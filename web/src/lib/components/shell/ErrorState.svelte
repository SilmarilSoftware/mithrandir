<script lang="ts">
	import Button from '../ui/Button.svelte';

	let { message, onretry }: { message: string; onretry?: () => void } = $props();
</script>

<div
	role="alert"
	class="flex flex-wrap items-center gap-3 rounded-lg border border-danger bg-danger-soft px-4 py-3 text-sm text-danger"
>
	<p class="flex-1">{message}</p>
	{#if onretry}<Button variant="outline" size="sm" onclick={onretry}>Try again</Button>{/if}
</div>
