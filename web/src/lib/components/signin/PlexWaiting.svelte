<script lang="ts">
	// Shown while Mithrandir waits for the person to approve the sign-in on
	// Plex. The link reopens Plex if the window was blocked or closed.
	let { authUrl }: { authUrl: string } = $props();

	const linkClass = 'font-medium text-primary underline-offset-4 hover:underline';
</script>

<div class="flex flex-col items-center gap-3 rounded-md bg-muted px-4 py-5 text-center text-sm">
	<span
		aria-hidden="true"
		class="size-5 animate-spin rounded-full border-2 border-primary border-t-transparent"
	></span>
	<p role="status" aria-live="polite">Waiting for you to approve the sign-in on Plex…</p>
	{#if authUrl}
		<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- plex.tv, not an app route -->
		<a class={linkClass} href={authUrl} target="_blank" rel="noopener noreferrer">
			Open Plex to approve
		</a>
	{/if}
</div>
