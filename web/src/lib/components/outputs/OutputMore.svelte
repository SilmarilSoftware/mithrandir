<script lang="ts">
	// A "More" button: a small menu of the actions that are not used often,
	// on a collection page and on each row of Home's library table. Choosing
	// one closes the menu; Escape and a click outside close it too.
	//
	// The menu is fixed to the viewport, under the button and lined up with
	// its right edge, so a rounded card that clips its overflow cannot cut it
	// off. It opens upward when there is no room below, and stays on screen.
	// A hint is a short line under the label that says what it does.
	type Action = {
		label: string;
		onselect: () => void;
		hint?: string;
		disabled?: boolean;
		danger?: boolean;
	};

	let { actions, label = 'More actions' }: { actions: Action[]; label?: string } = $props();
	const hinted = $derived(actions.some((a) => a.hint));

	let open = $state(false);
	let at = $state({ top: 0, left: 0 });
	let root: HTMLDivElement;
	let button: HTMLButtonElement;
	let menu = $state<HTMLDivElement>();
	const id = $props.id();

	/** The gap between the button and the menu, and the menu and the screen's edge. */
	const gap = 8;

	function place() {
		if (!menu) return;
		const b = button.getBoundingClientRect();
		const { offsetWidth: w, offsetHeight: h } = menu;
		const below = b.bottom + gap;
		const above = b.top - gap - h;
		const top = below + h <= window.innerHeight - gap || above < gap ? below : above;
		const left = b.right - w >= gap ? b.right - w : b.left;
		at = {
			top: Math.max(gap, top),
			left: Math.max(gap, Math.min(left, window.innerWidth - w - gap))
		};
	}

	$effect(() => {
		if (!open || !menu) return;
		place();
		// Scrolling anywhere, or a resize, moves the button: follow it.
		window.addEventListener('scroll', place, true);
		window.addEventListener('resize', place);
		return () => {
			window.removeEventListener('scroll', place, true);
			window.removeEventListener('resize', place);
		};
	});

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
		bind:this={button}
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
			bind:this={menu}
			{id}
			role="group"
			aria-label={label}
			style:top={`${at.top}px`}
			style:left={`${at.left}px`}
			class={[
				'fixed z-40 flex flex-col gap-1 rounded-lg border bg-surface p-2 shadow-lg',
				hinted ? 'w-64' : 'w-48'
			]}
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
					{#if action.hint}
						<span class="block text-xs text-muted-fg">{action.hint}</span>
					{/if}
				</button>
			{/each}
		</div>
	{/if}
</div>
