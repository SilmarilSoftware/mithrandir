<script lang="ts">
	import type { Snippet } from 'svelte';

	// The frame for pages a signed-out person sees: the name, one narrow column
	// for the page, and a footer.
	let { children, footer }: { children: Snippet; footer?: Snippet } = $props();
</script>

<div class="flex min-h-screen flex-col items-center justify-center gap-8 px-4 py-10">
	<header class="flex flex-col items-center gap-3 text-center">
		<span
			aria-hidden="true"
			class="flex size-11 items-center justify-center rounded-lg bg-primary text-xl font-semibold text-primary-fg shadow-xs"
		>
			M
		</span>
		<div class="flex flex-col gap-1">
			<h1 class="text-2xl font-semibold tracking-tight">Mithrandir</h1>
			<p class="text-sm text-muted-fg">Collections and playlists for your Plex server</p>
		</div>
	</header>
	<main class="w-full max-w-sm">{@render children()}</main>
	{#if footer}<footer>{@render footer()}</footer>{/if}
</div>
