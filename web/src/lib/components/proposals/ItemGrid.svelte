<script lang="ts">
	import type { components } from '$lib/api/schema';
	import Button from '../ui/Button.svelte';
	import Poster from '../poster/Poster.svelte';

	type Item = components['schemas']['ItemSummary'];

	let {
		items,
		editable,
		disabled = false,
		onremove
	}: {
		items: Item[];
		editable: boolean;
		/** True while a save is in flight, so edits cannot race each other. */
		disabled?: boolean;
		onremove: (id: string) => void;
	} = $props();
</script>

<ul aria-label="Titles" class="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-5">
	{#each items as item (item.id)}
		<li aria-label={item.title} class="flex flex-col gap-1.5">
			<Poster itemId={item.id} title={item.title} />
			<span class="truncate text-sm font-medium" title={item.title}>{item.title}</span>
			<div class="flex items-center justify-between gap-2 text-xs text-muted-fg">
				<span>{item.year || ''}</span>
				{#if editable}
					<Button
						size="sm"
						variant="ghost"
						class="h-7 px-2"
						{disabled}
						aria-label={`Remove ${item.title}`}
						onclick={() => onremove(item.id)}
					>
						Remove
					</Button>
				{/if}
			</div>
		</li>
	{/each}
</ul>
