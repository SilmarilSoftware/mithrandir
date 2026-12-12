<script lang="ts">
	import { cn } from '#lib/utils.ts';

	let {
		checked,
		label,
		disabled = false,
		onchange
	}: {
		checked: boolean;
		/** The switch's accessible name. */
		label: string;
		disabled?: boolean;
		onchange: (checked: boolean) => void;
	} = $props();
</script>

<!-- An on/off switch: a button with the switch role, so screen readers say on or off. -->
<button
	type="button"
	role="switch"
	aria-checked={checked}
	aria-label={label}
	{disabled}
	onclick={() => onchange(!checked)}
	class={cn(
		'relative inline-flex h-6 w-11 shrink-0 items-center rounded-full border transition-colors focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none disabled:opacity-50',
		checked ? 'border-primary bg-primary' : 'bg-muted'
	)}
>
	<span
		aria-hidden="true"
		class={cn(
			'inline-block size-4 rounded-full bg-fg shadow-xs transition-transform',
			checked ? 'translate-x-6 bg-primary-fg' : 'translate-x-1'
		)}
	></span>
</button>
