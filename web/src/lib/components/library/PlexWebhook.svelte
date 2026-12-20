<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';
	import WebhookSteps from './WebhookSteps.svelte';
	import WebhookUrl from './WebhookUrl.svelte';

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

	const shown = $derived(current ?? webhook);
	const url = $derived(shown.path ? location.origin + shown.path : '');

	async function rotate() {
		busy = true;
		failure = '';
		const { data, error } = await api.POST('/api/v1/admin/plex-webhook/rotate');
		busy = false;
		if (data) current = data;
		else failure = problemDetail(error, 'Could not make a webhook URL.');
	}
</script>

<Card
	title="Plex webhook"
	description="Plex can tell Mithrandir the moment it adds a movie or show, so new ones sync right away. Webhooks need Plex Pass and a URL your Plex server can reach. Without them, the scheduled sync finds new ones."
>
	{#if url}
		<WebhookUrl {url}>
			<Button variant="outline" size="sm" disabled={busy} onclick={rotate}>Rotate</Button>
		</WebhookUrl>
		<WebhookSteps />
		<p class="text-sm text-muted-fg">
			{#if shown.lastEventAt}
				Last event from Plex <RelativeTime at={shown.lastEventAt} {now} />.
			{:else}
				No event from Plex yet. Play anything in Plex to test it.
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
