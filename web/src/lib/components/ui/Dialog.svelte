<script lang="ts">
	import { Dialog } from 'bits-ui';
	import type { Snippet } from 'svelte';

	let {
		open = $bindable(false),
		title,
		description,
		children,
		footer
	}: {
		open?: boolean;
		title: string;
		description?: string;
		children?: Snippet;
		footer?: Snippet;
	} = $props();
</script>

<Dialog.Root bind:open>
	<Dialog.Portal>
		<Dialog.Overlay class="fixed inset-0 z-40 bg-black/40" />
		<Dialog.Content
			class="fixed top-1/2 left-1/2 z-50 flex w-[calc(100%-2rem)] max-w-md -translate-x-1/2 -translate-y-1/2 flex-col gap-4 rounded-lg border bg-surface p-6 shadow-lg"
		>
			<header class="flex flex-col gap-1">
				<Dialog.Title class="text-lg font-semibold">{title}</Dialog.Title>
				{#if description}
					<Dialog.Description class="text-sm text-muted-fg">{description}</Dialog.Description>
				{/if}
			</header>
			{@render children?.()}
			{#if footer}<footer class="flex justify-end gap-2">{@render footer()}</footer>{/if}
		</Dialog.Content>
	</Dialog.Portal>
</Dialog.Root>
