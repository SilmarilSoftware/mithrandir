<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';

	type Status = components['schemas']['IndexStatusOutputBody'];

	let { libraryId, status }: { libraryId: string; status: Status } = $props();

	// A failed run leaves the previous index in place, and chat keeps using it.
	const usable = $derived(status.state === 'ready' || !!status.readyAt);
</script>

{#if !usable}
	<p role="note" class="rounded-lg border bg-muted px-4 py-3 text-sm">
		{#if status.state === 'building'}
			The semantic index is still being built, so search by meaning is unavailable for now.
		{:else}
			This library has no semantic index yet, so search by meaning is unavailable.
		{/if}
		Chat can still filter by title, year, genre and people.
		<a href={resolve(`libraries/${libraryId}`)} class="underline">See the index state</a>
	</p>
{/if}
