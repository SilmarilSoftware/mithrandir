<script lang="ts">
	// A group's tick box: on, off, or some (indeterminate).
	let {
		on,
		some = false,
		label,
		onchange
	}: { on: boolean; some?: boolean; label: string; onchange: (on: boolean) => void } = $props();
</script>

<input
	type="checkbox"
	aria-label={label}
	class="size-4 shrink-0 accent-primary"
	checked={on}
	indeterminate={some}
	onchange={(e) => onchange(e.currentTarget.checked)}
/>
