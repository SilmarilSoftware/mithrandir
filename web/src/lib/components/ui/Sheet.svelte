<script lang="ts">
	import { Dialog } from 'bits-ui';
	import type { Snippet } from 'svelte';

	// A panel that slides in from the left edge, such as a phone's list of
	// conversations. Escape, a click outside and the close button shut it.
	let {
		open = $bindable(false),
		title,
		children
	}: { open?: boolean; title: string; children: Snippet } = $props();
</script>

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-40 bg-black/50" />
		<Dialog.Content
			class="fixed inset-y-0 left-0 z-50 flex w-[min(20rem,85vw)] flex-col gap-4 overflow-y-auto border-r bg-surface p-4 pb-[calc(1rem+env(safe-area-inset-bottom))] shadow-lg"
		>
			<header class="flex items-center justify-between gap-2">
				<Dialog.Title class="font-display text-lg font-semibold">{title}</Dialog.Title>
				<Dialog.Close
					aria-label="Close"
					class="flex size-11 items-center justify-center rounded-md text-muted-fg hover:bg-muted hover:text-fg"
				>
					<svg viewBox="0 0 16 16" class="size-4" aria-hidden="true">
						<path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" stroke-width="1.5" fill="none" />
					</svg>
				</Dialog.Close>
			</header>
			{@render children()}
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
