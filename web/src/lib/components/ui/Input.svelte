<script lang="ts">
	import type { HTMLInputAttributes } from 'svelte/elements';
	import { cn } from '#lib/utils.ts';

	let { value = $bindable(), class: className, ...rest }: HTMLInputAttributes = $props();
</script>

<input
	bind:value
	class={cn(
		'h-9 w-full min-w-0 rounded-md border bg-surface px-3 text-sm placeholder:text-muted-fg disabled:opacity-50 aria-invalid:border-danger',
		className
	)}
	{...rest}
/>
