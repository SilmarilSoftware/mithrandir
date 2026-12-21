<script lang="ts">
	import Button from '../ui/Button.svelte';

	let {
		text,
		label
	}: {
		/** What to show and copy. */
		text: string;
		/** Names the line and its Copy button. */
		label: string;
	} = $props();

	let copied = $state(false);

	// New text has not been copied yet.
	$effect(() => {
		void text;
		copied = false;
	});

	async function copy() {
		try {
			await navigator.clipboard.writeText(text);
			copied = true;
		} catch {
			// No clipboard (an insecure origin, or the browser refused): the text
			// stays on screen to copy by hand.
		}
	}
</script>

<div class="flex flex-wrap items-center gap-2">
	<code aria-label={label} class="min-w-0 flex-1 rounded-md bg-muted px-3 py-2 text-sm break-all">
		{text}
	</code>
	<Button variant="outline" size="sm" aria-label={`Copy ${label.toLowerCase()}`} onclick={copy}>
		{copied ? 'Copied' : 'Copy'}
	</Button>
</div>
