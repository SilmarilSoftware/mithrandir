<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { untrack } from 'svelte';
	import type { SetupFlow } from '#lib/onboarding/flow.svelte.ts';
	import WebhookUrl from '../library/WebhookUrl.svelte';
	import Button from '../ui/Button.svelte';

	let { flow }: { flow: SetupFlow } = $props();

	// How often the step asks whether Plex has sent an event: gently, since
	// the admin is off in Plex pasting the URL.
	const pollMs = 5000;

	const path = $derived(flow.webhook?.path ?? null);
	const url = $derived(path ? location.origin + path : '');
	// Any event counts, so playing anything in Plex tests the webhook.
	const connected = $derived(!!flow.webhook?.lastEventAt);

	// Opening the step makes the URL when there is none yet.
	$effect(() => untrack(() => void flow.makeWebhook()));

	// Until Plex sends an event, ask again now and then; with no URL yet (it
	// could not be loaded or made), try making it again instead.
	$effect(() => {
		if (connected) return;
		const timer = setInterval(
			() => void (flow.webhook?.path ? flow.loadWebhook() : flow.makeWebhook()),
			pollMs
		);
		return () => clearInterval(timer);
	});

	// Skipping and finishing both end setup: the step never holds it up.
	const finish = () => void goto(resolve(''));
</script>

<p class="text-sm">
	Plex can tell Mithrandir the moment it adds a movie or show, so new ones show up right away. It
	needs Plex Pass and a URL your Plex server can reach; without it, the scheduled sync still finds
	them.
</p>
{#if url}
	<WebhookUrl {url} />
	<ol class="list-decimal space-y-1 pl-5 text-sm">
		<li>In Plex, open Settings › Webhooks and choose Add Webhook.</li>
		<li>Paste the URL above and press Save Changes.</li>
	</ol>
	<p
		role="status"
		aria-label="Webhook check"
		class={connected ? 'text-sm font-medium text-success' : 'text-sm text-muted-fg'}
	>
		{#if connected}
			Plex is connected.
		{:else}
			Waiting for Plex… Play anything in Plex to test it.
		{/if}
	</p>
{/if}
{#if flow.webhookFailure}
	<p role="alert" class="text-sm text-danger">{flow.webhookFailure}</p>
{/if}
<div class="flex flex-wrap items-center gap-3">
	{#if connected}
		<Button onclick={finish}>Done</Button>
	{:else}
		<Button variant="outline" onclick={finish}>Skip for now</Button>
	{/if}
	<p class="text-sm text-muted-fg">
		You can set this up later in
		<a href={resolve('settings/servers')} class="underline">Settings › Plex servers</a>.
	</p>
</div>
