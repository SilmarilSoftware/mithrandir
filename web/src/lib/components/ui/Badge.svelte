<script lang="ts">
	import type { Snippet } from 'svelte';
	import { tv, type VariantProps } from 'tailwind-variants';

	const badge = tv({
		base: 'inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium whitespace-nowrap',
		variants: {
			tone: {
				neutral: 'bg-muted text-muted-fg',
				accent: 'bg-accent text-accent-fg',
				success: 'bg-success-soft text-success',
				danger: 'bg-danger-soft text-danger'
			}
		},
		defaultVariants: { tone: 'neutral' }
	});

	let { tone, children }: { tone?: VariantProps<typeof badge>['tone']; children: Snippet } =
		$props();
</script>

<span class={badge({ tone })}>{@render children()}</span>
