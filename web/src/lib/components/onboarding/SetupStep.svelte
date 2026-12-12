<script lang="ts">
	import type { Snippet } from 'svelte';
	import { cn } from '#lib/utils.ts';
	import Badge from '../ui/Badge.svelte';

	let {
		number,
		title,
		done,
		optional = false,
		open,
		summary,
		ontoggle,
		children
	}: {
		number: number;
		title: string;
		done: boolean;
		/** Whether setup is finished without it; shown beside the title. */
		optional?: boolean;
		open: boolean;
		/** One line on what was set up, shown while the step is closed. */
		summary?: string;
		ontoggle: () => void;
		children: Snippet;
	} = $props();

	const panelId = $props.id();
</script>

<!-- One step of first-time setup: a header that opens and closes it, and its content. -->
<li>
	<section
		aria-label={title}
		class={cn(
			'rounded-lg border bg-surface shadow-xs transition-shadow',
			open && 'shadow-sm ring-1 ring-ring/40'
		)}
	>
		<h3>
			<button
				type="button"
				class="flex w-full items-center gap-4 rounded-lg p-4 text-left hover:bg-muted/50"
				aria-expanded={open}
				aria-controls={panelId}
				onclick={ontoggle}
			>
				<span
					aria-hidden="true"
					class={cn(
						'flex size-8 shrink-0 items-center justify-center rounded-full border text-sm font-semibold',
						done && 'border-success bg-success-soft text-success',
						!done && open && 'border-primary bg-primary text-primary-fg',
						!done && !open && 'text-muted-fg'
					)}
				>
					{#if done}
						<svg
							viewBox="0 0 16 16"
							class="size-4"
							fill="none"
							stroke="currentColor"
							stroke-width="2"
						>
							<path d="M3 8.5 6.5 12 13 4.5" stroke-linecap="round" stroke-linejoin="round" />
						</svg>
					{:else}
						{number}
					{/if}
				</span>
				<span class="flex min-w-0 flex-1 flex-col">
					<span class="flex flex-wrap items-center gap-2">
						<span class="font-medium">{title}</span>
						{#if optional}<Badge>Optional</Badge>{/if}
					</span>
					{#if summary && !open}
						<span class="truncate text-sm text-muted-fg">{summary}</span>
					{/if}
				</span>
				{#if done}<span class="text-sm text-success">Done</span>{/if}
			</button>
		</h3>
		{#if open}
			<div id={panelId} class="flex flex-col gap-4 border-t px-4 py-5 md:pl-16">
				{@render children()}
			</div>
		{/if}
	</section>
</li>
