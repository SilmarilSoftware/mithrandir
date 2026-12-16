<script lang="ts" generics="T extends string">
	// Keep a short, fixed set of mutually exclusive filters visible.
	let {
		label,
		options,
		value,
		onpick
	}: {
		label: string;
		options: { value: T; label: string; count?: number }[];
		value: T;
		onpick: (value: T) => void;
	} = $props();
</script>

<div role="group" aria-label={label} class="flex shrink-0 flex-wrap items-center gap-x-4">
	{#each options as option (option.value)}
		<button
			type="button"
			aria-pressed={value === option.value}
			class="min-h-10 min-w-10 cursor-pointer border-b-2 border-transparent px-1 text-sm font-medium whitespace-nowrap text-muted-fg hover:text-fg aria-pressed:border-accent aria-pressed:text-fg"
			onclick={() => onpick(option.value)}
		>
			{option.label}
			{#if option.count !== undefined}
				<span class="tabular-nums">{option.count}</span>
			{/if}
		</button>
	{/each}
</div>
