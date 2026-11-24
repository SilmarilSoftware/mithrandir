<script lang="ts">
	let { label, value, max }: { label: string; value: number; max: number } = $props();

	const percent = $derived(max > 0 ? Math.min(100, Math.round((value / max) * 100)) : 0);
</script>

<div
	role="progressbar"
	aria-label={label}
	aria-valuemin={0}
	aria-valuemax={max}
	aria-valuenow={value}
	class="h-2 w-full overflow-hidden rounded-full bg-muted"
>
	<div class="h-full rounded-full bg-primary transition-[width]" style:width="{percent}%"></div>
</div>
