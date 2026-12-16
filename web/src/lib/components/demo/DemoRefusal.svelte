<script lang="ts">
	import { demoRefusal, projectURL } from '#lib/demo.svelte.ts';
	import Button from '../ui/Button.svelte';
	import { buttonVariants } from '../ui/button';
	import Dialog from '../ui/Dialog.svelte';

	// The public demo's pop-up for a change it keeps the same for everyone,
	// such as a delete, a setting or signing out. The API says which.
</script>

<Dialog bind:open={demoRefusal.open} title="You're in the demo" description={demoRefusal.message}>
	<p class="text-sm text-muted-fg">
		Install Mithrandir to do this with your own Plex server and AI model.
	</p>
	{#snippet footer()}
		<Button variant="outline" onclick={() => (demoRefusal.open = false)}>Keep exploring</Button>
		<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- another site -->
		<a href={projectURL} class={buttonVariants()} rel="noopener">Get Mithrandir</a>
	{/snippet}
</Dialog>
