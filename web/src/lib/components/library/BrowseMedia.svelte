<script lang="ts">
	import { Popover } from 'bits-ui';
	import { onMount } from 'svelte';
	import type { components } from '#lib/api/schema.js';
	import LibraryList from './LibraryList.svelte';

	let { libraries }: { libraries: components['schemas']['Library'][] } = $props();
	let open = $state(false);

	// Old bookmarks targeted the list at the foot of Collections.
	onMount(() => {
		if (window.location.hash === '#browse-heading') open = true;
	});
</script>

<Popover.Root bind:open>
	<Popover.Trigger
		id="browse-heading"
		class="group inline-flex h-11 scroll-mt-20 items-center gap-2 rounded-md px-3 text-sm font-medium hover:bg-raised aria-expanded:bg-raised"
	>
		Browse media
		<svg
			aria-hidden="true"
			class="size-4 text-muted-fg group-aria-expanded:rotate-180"
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="2"
			stroke-linecap="round"
			stroke-linejoin="round"
		>
			<path d="m6 9 6 6 6-6" />
		</svg>
	</Popover.Trigger>
	<Popover.Portal>
		<Popover.Content
			aria-label="Browse media"
			align="end"
			sideOffset={6}
			collisionPadding={12}
			class="z-[60] max-h-[min(26rem,var(--bits-floating-available-height))] w-80 max-w-[calc(100vw-1.5rem)] overflow-y-auto overscroll-contain rounded-lg border bg-surface p-2 text-fg shadow-lg outline-none"
		>
			<LibraryList {libraries} />
		</Popover.Content>
	</Popover.Portal>
</Popover.Root>
