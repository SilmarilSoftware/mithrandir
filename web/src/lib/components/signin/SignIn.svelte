<script lang="ts">
	import { onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '$lib/api/client';
	import type { SignInKind } from '$lib/signin';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';
	import LinkProblem from './LinkProblem.svelte';
	import PlexWaiting from './PlexWaiting.svelte';
	import { deadLinkHelp, headings, intros } from './copy';

	let {
		kind,
		capability = '',
		returnTo = '/',
		pollMs = 2000
	}: { kind: SignInKind; capability?: string; returnTo?: string; pollMs?: number } = $props();

	// ready: the sign-in button. waiting: a Plex PIN is out for approval.
	// deadLink: the server no longer accepts this setup or invitation link.
	let phase = $state<'ready' | 'waiting' | 'deadLink'>('ready');
	let failure = $state('');
	let authUrl = $state('');
	let stopped = false;
	onDestroy(() => (stopped = true));

	const linkMissing = $derived(kind !== 'login' && !capability);

	const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

	function fail(message: string, popup: Window | null) {
		popup?.close();
		failure = message;
		phase = 'ready';
	}

	async function signIn() {
		phase = 'waiting';
		failure = '';
		authUrl = '';
		// Open the window inside the click so popup blockers allow it, then
		// point it at Plex once the server has made a PIN.
		const popup = window.open('', '_blank');
		const started = await api.POST('/api/v1/auth/plex/start', {
			body: { kind, ...(capability ? { capability } : {}), returnTo }
		});
		if (!started.data) {
			if (started.response.status === 404 && kind !== 'login') {
				popup?.close();
				phase = 'deadLink';
				return;
			}
			return fail('Mithrandir could not start a Plex sign-in. Try again.', popup);
		}
		// Demo mode answers with a path on this site; the blank popup has no
		// base URL of its own to resolve it against.
		authUrl = new URL(started.data.authUrl, window.location.href).href;
		if (popup) popup.location.href = authUrl;

		while (!stopped) {
			const polled = await api.POST('/api/v1/auth/plex/poll');
			if (polled.data?.status === 'signedIn') {
				popup?.close();
				// returnTo is a path on this site, checked by safeReturnTo and the server.
				// eslint-disable-next-line svelte/no-navigation-without-resolve
				await goto(polled.data.returnTo || returnTo, { invalidateAll: true });
				return;
			}
			if (!polled.data) {
				const status = polled.response.status;
				return fail(
					status === 403
						? 'This Plex account has no Mithrandir user yet; ask your admin for an invitation.'
						: status === 404
							? 'The sign-in expired or was cancelled. Try again.'
							: 'Plex did not answer. Try again in a moment.',
					popup
				);
			}
			await wait(pollMs);
		}
	}
</script>

<Card title={headings[kind]} description={linkMissing ? undefined : intros[kind]}>
	{#if linkMissing}
		<LinkProblem
			title="This link is incomplete."
			help="Open the whole link you were given, including the part after #."
		/>
	{:else if phase === 'deadLink' && kind !== 'login'}
		<LinkProblem title="This link has expired or was already used." help={deadLinkHelp[kind]} />
	{:else if phase === 'waiting'}
		<PlexWaiting {authUrl} />
	{:else}
		{#if failure}<ErrorState message={failure} />{/if}
		<Button class="w-full" onclick={signIn}>Sign in with Plex</Button>
	{/if}
</Card>
