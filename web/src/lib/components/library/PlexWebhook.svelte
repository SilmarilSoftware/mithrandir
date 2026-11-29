<script lang="ts">
	import { api, problemDetail } from '$lib/api/client';
	import type { components } from '$lib/api/schema';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';

	type Status = components['schemas']['PlexWebhookStatus'];

	let {
		webhook,
		now = () => new Date()
	}: {
		/** The webhook as the page loaded it. */
		webhook: Status;
		now?: () => Date;
	} = $props();

	let current = $state<Status | null>(null);
	let busy = $state(false);
	let failure = $state('');
	let copied = $state(false);

	const shown = $derived(current ?? webhook);
	const url = $derived(shown.path ? location.origin + shown.path : '');

	async function rotate() {
		busy = true;
		failure = '';
		const { data, error } = await api.POST('/api/v1/admin/plex-webhook/rotate');
		busy = false;
		if (data) {
			current = data;
			copied = false;
		} else failure = problemDetail(error, 'Could not make a webhook URL.');
	}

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

<Card
	title="Plex webhook"
	description="Paste this URL into Plex under Settings › Webhooks, and new films sync as soon as Plex adds them. Webhooks need Plex Pass and a URL your Plex server can reach. Without them, the scheduled sync finds new films."
>
	{#if url}
		<div class="flex flex-wrap items-center gap-2">
			<code
				data-testid="webhook-url"
				class="min-w-0 flex-1 rounded-md bg-muted px-3 py-2 text-sm break-all"
			>
				{url}
			</code>
			<Button variant="outline" size="sm" onclick={copy}>{copied ? 'Copied' : 'Copy'}</Button>
			<Button variant="outline" size="sm" disabled={busy} onclick={rotate}>Rotate</Button>
		</div>
		<p class="text-sm text-muted-fg">
			{#if shown.lastEventAt}
				Last event from Plex <RelativeTime at={shown.lastEventAt} {now} />.
			{:else}
				No event from Plex yet.
			{/if}
			Rotating makes a new URL and the old one stops working.
		</p>
	{:else}
		<div>
			<Button disabled={busy} onclick={rotate}>Make webhook URL</Button>
		</div>
	{/if}
	{#if failure}<p role="alert" class="text-sm text-danger">{failure}</p>{/if}
</Card>
