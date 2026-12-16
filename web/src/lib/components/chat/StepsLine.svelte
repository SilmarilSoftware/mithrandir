<script lang="ts">
	import { stepLine, turnLine, type Step } from './steps';

	// A turn's tool calls as one quiet line. With more than one call the line
	// opens to show each of them, in the words of the library's media type.
	let { steps, library, mediaType }: { steps: Step[]; library: string; mediaType?: string } =
		$props();

	const line = $derived(turnLine(steps, library, mediaType));
</script>

{#snippet icon()}
	<svg
		aria-hidden="true"
		viewBox="0 0 24 24"
		class="size-3.5 shrink-0"
		fill="none"
		stroke="currentColor"
		stroke-width="2"
		stroke-linecap="round"
	>
		<circle cx="11" cy="11" r="7" />
		<path d="M20 20l-3.5-3.5" />
	</svg>
{/snippet}

{#if steps.length > 1}
	<details class="group text-sm text-muted-fg">
		<summary
			class="flex cursor-pointer list-none items-center gap-2 hover:text-fg [&::-webkit-details-marker]:hidden"
		>
			{@render icon()}
			<span>{line}</span>
			<span aria-hidden="true" class="text-xs transition-transform group-open:rotate-90">›</span>
		</summary>
		<ol aria-label="Steps" class="mt-2 ml-5.5 flex flex-col gap-1 border-l pl-3 text-xs">
			{#each steps as s, i (i)}
				<li>{stepLine(s, library, mediaType)}</li>
			{/each}
		</ol>
	</details>
{:else if steps.length}
	<p class="flex items-center gap-2 text-sm text-muted-fg">{@render icon()}<span>{line}</span></p>
{/if}
