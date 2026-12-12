<script lang="ts">
	import Button from '#lib/components/ui/Button.svelte';
	import Card from '#lib/components/ui/Card.svelte';

	let { link }: { link: string } = $props();

	let copied = $state(false);

	async function copy() {
		try {
			await navigator.clipboard.writeText(link);
			copied = true;
		} catch {
			// No clipboard (an insecure origin, or the browser refused): the link
			// stays on screen to copy by hand.
		}
	}
</script>

<Card
	title="Invitation link"
	description="Send it now: it is shown only once and works for 24 hours."
>
	<div class="flex flex-wrap items-center gap-2">
		<code
			data-testid="invitation-link"
			class="min-w-0 flex-1 rounded-md bg-muted px-3 py-2 text-sm break-all"
		>
			{link}
		</code>
		<Button variant="outline" size="sm" onclick={copy}>{copied ? 'Copied' : 'Copy link'}</Button>
	</div>
</Card>
