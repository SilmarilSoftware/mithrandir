<script lang="ts">
	let { open }: { open: boolean } = $props();
</script>

<svg
	viewBox="0 0 16 16"
	aria-hidden="true"
	class={['size-4 shrink-0 text-muted-fg transition-transform', open && 'rotate-90']}
	fill="none"
	stroke="currentColor"
	stroke-width="2"
>
	<path d="M6 3.5 10.5 8 6 12.5" stroke-linecap="round" stroke-linejoin="round" />
</svg>
