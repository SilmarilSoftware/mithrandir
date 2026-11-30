<script lang="ts">
	import type { Snippet } from 'svelte';
	import Button from '../ui/Button.svelte';

	let {
		url,
		children
	}: {
		/** The webhook's full URL, secret included. */
		url: string;
		/** More buttons after Copy. */
		children?: Snippet;
	} = $props();

	let copied = $state(false);

	// A new URL has not been copied yet.
	$effect(() => {
		void url;
		copied = false;
	});

	async function copy() {
		try {
			await navigator.clipboard.writeText(url);
			copied = true;
		} catch {
			// No clipboard (an insecure origin, or the browser refused): the URL
			// stays on screen to copy by hand.
		}
	}
</script>

<!-- The Plex webhook URL with a Copy button, in Settings and in setup. -->
<div class="flex flex-wrap items-center gap-2">
	<code
		data-testid="webhook-url"
		class="min-w-0 flex-1 rounded-md bg-muted px-3 py-2 text-sm break-all"
	>
		{url}
	</code>
	<Button variant="outline" size="sm" onclick={copy}>{copied ? 'Copied' : 'Copy'}</Button>
	{@render children?.()}
</div>
