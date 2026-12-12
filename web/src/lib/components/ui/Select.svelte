<script lang="ts">
	import type { HTMLSelectAttributes } from 'svelte/elements';
	import { cn } from '#lib/utils.ts';

	let { value = $bindable(), class: className, children, ...rest }: HTMLSelectAttributes = $props();
</script>

<select
	bind:value
	class={cn(
		'h-9 w-full min-w-0 rounded-md border bg-surface px-2 text-sm disabled:opacity-50',
		className
	)}
	{...rest}
>
	{@render children?.()}
</select>
