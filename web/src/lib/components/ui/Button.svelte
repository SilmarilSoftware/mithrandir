<script lang="ts">
	import type { HTMLButtonAttributes } from 'svelte/elements';
	import { cn } from '#lib/utils.ts';
	import { buttonVariants, type ButtonSize, type ButtonVariant } from './button';

	let {
		variant,
		size,
		type = 'button',
		class: className,
		children,
		...rest
	}: HTMLButtonAttributes & { variant?: ButtonVariant; size?: ButtonSize } = $props();
</script>

<button {type} class={cn(buttonVariants({ variant, size }), className)} {...rest}>
	{@render children?.()}
</button>
