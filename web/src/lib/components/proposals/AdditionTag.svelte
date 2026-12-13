<script lang="ts">
	// Marks a proposal that adds films to a collection that already exists,
	// so it never reads as a new one. title names that collection; it is
	// empty once Mithrandir no longer manages it.
	let { title = '', id }: { title?: string; id?: string } = $props();
</script>

<span
	{id}
	class="inline-flex max-w-full items-center gap-1 rounded-full border border-accent px-2 py-0.5 text-xs font-medium text-fg"
>
	<svg viewBox="0 0 24 24" class="size-3 shrink-0 text-accent" aria-hidden="true">
		<path d="M12 5v14M5 12h14" stroke="currentColor" stroke-width="3" stroke-linecap="round" />
	</svg>
	<span class="truncate">Adds to {title || 'a collection'}</span>
</span>
