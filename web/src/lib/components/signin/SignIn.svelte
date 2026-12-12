<script lang="ts">
	import { onDestroy, onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '#lib/api/client.ts';
	import type { SignInKind } from '#lib/signin.ts';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';
	import LinkProblem from './LinkProblem.svelte';
	import PlexWaiting from './PlexWaiting.svelte';
	import { deadLinkHelp, headings, intros, setup } from './copy';

	let {
		kind,
		capability = '',
		returnTo = '/',
		pollMs = 2000
	}: { kind: SignInKind; capability?: string; returnTo?: string; pollMs?: number } = $props();

	// ready: the sign-in button. waiting: a Plex PIN is out for approval.
	// deadLink: the server no longer accepts this invitation link.
	let phase = $state<'ready' | 'waiting' | 'deadLink'>('ready');
	// Before anyone has set Mithrandir up, a login makes the Plex server's
	// owner the admin, but only at its IP address or home network name.
	let settingUp = $state(false);
	let wrongAddress = $state(false);
	let failure = $state('');
	let authUrl = $state('');
	let stopped = false;
	onDestroy(() => (stopped = true));

	const linkMissing = $derived(kind !== 'login' && !capability);

	onMount(async () => {
		if (kind !== 'login') return;
		const { data } = await api.GET('/api/v1/setup');
		settingUp = data?.claimed === false;
		wrongAddress = settingUp && data?.claimableHere === false;
	});

	const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

	function fail(message: string, popup: Window | null) {
		popup?.close();
		failure = message;
		phase = 'ready';
	}

	// What to tell the person when the poll refuses the sign-in.
	function pollFailure(status: number, detail: string): string {
		if (detail.startsWith('server_owner_required')) return setup.notOwner;
		if (status === 403)
			return 'This Plex account has no Mithrandir user yet; ask your admin for an invitation.';
		if (status === 404) return 'The sign-in expired or was cancelled. Try again.';
		return 'Plex did not answer. Try again in a moment.';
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
				await goto(polled.data.returnTo || returnTo, { refreshAll: true });
				return;
			}
			if (!polled.data) {
				const status = polled.response.status;
				const detail = polled.error?.detail ?? '';
				if (detail.startsWith('setup_address_required')) {
					popup?.close();
					wrongAddress = true;
					phase = 'ready';
					return;
				}
				return fail(pollFailure(status, detail), popup);
			}
			await wait(pollMs);
		}
	}
</script>

<Card
	title={settingUp ? setup.heading : headings[kind]}
	description={linkMissing || wrongAddress ? undefined : settingUp ? setup.intro : intros[kind]}
>
	{#if wrongAddress}
		<LinkProblem title={setup.wrongAddress} help={setup.wrongAddressHelp} signInLink={false} />
	{:else if linkMissing}
		<LinkProblem
			title="This link is incomplete."
			help="Open the whole link you were given, including the part after #."
		/>
	{:else if phase === 'deadLink' && kind !== 'login'}
		<LinkProblem title="This link has expired or was already used." help={deadLinkHelp} />
	{:else if phase === 'waiting'}
		<PlexWaiting {authUrl} />
	{:else}
		{#if failure}<ErrorState message={failure} />{/if}
		<Button class="w-full" onclick={signIn}>Sign in with Plex</Button>
	{/if}
</Card>
