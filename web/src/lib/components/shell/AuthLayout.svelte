<script lang="ts">
	import type { Snippet } from 'svelte';
	import Rune from './Rune.svelte';
	import Wizard from './Wizard.svelte';

	// The frame for pages a signed-out person sees: the wizard and the name, one
	// narrow column for the page, and a footer.
	let { children, footer }: { children: Snippet; footer?: Snippet } = $props();
</script>

<div class="flex min-h-screen flex-col items-center justify-center gap-8 px-4 py-10">
	<header class="flex flex-col items-center gap-3 text-center">
		<Wizard class="w-44 text-fg" />
		<div class="flex flex-col items-center gap-1">
			<h1 class="flex items-center gap-1 text-2xl font-semibold tracking-tight lowercase">
				<Rune class="size-8 text-accent" />Mithrandir
			</h1>
			<p class="text-sm text-muted-fg">Collections and playlists for your Plex server</p>
		</div>
	</header>
	<main class="w-full max-w-sm">{@render children()}</main>
	{#if footer}<footer>{@render footer()}</footer>{/if}
</div>
