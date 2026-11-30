<script lang="ts">
	// The "More" button on a collection page: a small menu of the actions
	// that are not used often. Choosing one closes the menu; Escape and a
	// click outside close it too.
	type Action = { label: string; onselect: () => void; disabled?: boolean; danger?: boolean };

	let { actions, label = 'More actions' }: { actions: Action[]; label?: string } = $props();

	let open = $state(false);
	let root: HTMLDivElement;
	const id = $props.id();

	function outside(event: MouseEvent) {
		if (open && !root.contains(event.target as Node)) open = false;
	}
	function escape(event: KeyboardEvent) {
		if (open && event.key === 'Escape') open = false;
	}
</script>

<svelte:window onclick={outside} onkeydown={escape} />

<div class="relative" bind:this={root}>
	<button
		type="button"
		aria-label={label}
		aria-expanded={open}
		aria-controls={id}
		class="inline-flex size-9 items-center justify-center rounded-md border bg-surface hover:bg-muted"
		onclick={() => (open = !open)}
	>
		<svg viewBox="0 0 24 24" class="size-4" aria-hidden="true">
			<circle cx="5" cy="12" r="1.6" fill="currentColor" />
			<circle cx="12" cy="12" r="1.6" fill="currentColor" />
			<circle cx="19" cy="12" r="1.6" fill="currentColor" />
		</svg>
	</button>
	{#if open}
		<div
			{id}
			role="group"
			aria-label={label}
			class="absolute left-0 z-40 mt-2 flex w-48 flex-col gap-1 rounded-lg border bg-surface p-2 shadow-lg sm:right-0 sm:left-auto"
		>
			{#each actions as action (action.label)}
				<button
					type="button"
					disabled={action.disabled}
					class={[
						'rounded-md px-3 py-2 text-left text-sm hover:bg-raised disabled:pointer-events-none disabled:opacity-50',
						action.danger && 'text-danger'
					]}
					onclick={() => {
						open = false;
						action.onselect();
					}}
				>
					{action.label}
				</button>
			{/each}
		</div>
	{/if}
</div>
