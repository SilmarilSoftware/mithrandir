<script lang="ts">
	import { onDestroy } from 'svelte';
	import { goto } from '$app/navigation';
	import { api } from '$lib/api/client';
	import type { SignInKind } from '$lib/signin';

	let {
		kind,
		capability = '',
		returnTo = '/',
		pollMs = 2000
	}: { kind: SignInKind; capability?: string; returnTo?: string; pollMs?: number } = $props();

	const headings: Record<SignInKind, string> = {
		login: 'Sign in',
		setup: 'Set up Mithrandir',
		member: 'Accept your invitation'
	};
	const intros: Record<SignInKind, string> = {
		login: 'Sign in with the Plex account you use on your server.',
		setup: 'Sign in with your Plex account to become this instance’s admin.',
		member: 'Sign in with your Plex account to join this Mithrandir.'
	};

	let busy = $state(false);
	let failure = $state('');
	let authUrl = $state('');
	let stopped = false;
	onDestroy(() => (stopped = true));

	const linkMissing = $derived(kind !== 'login' && !capability);

	const wait = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

	function fail(message: string, popup: Window | null) {
		popup?.close();
		failure = message;
		busy = false;
	}

	async function signIn() {
		busy = true;
		failure = '';
		authUrl = '';
		// Open the window inside the click so popup blockers allow it, then
		// point it at Plex once the server has made a PIN.
		const popup = window.open('', '_blank');
		const started = await api.POST('/api/v1/auth/plex/start', {
			body: { kind, ...(capability ? { capability } : {}), returnTo }
		});
		if (!started.data) {
			const status = started.response.status;
			return fail(
				status === 404
					? 'This link has expired or was already used. Ask for a new one.'
					: 'Mithrandir could not start a Plex sign-in. Try again.',
				popup
			);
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

<section class="flex w-full max-w-sm flex-col gap-4">
	<h2 class="text-2xl font-semibold">{headings[kind]}</h2>
	{#if linkMissing}
		<p role="alert" class="text-red-700">
			This link is incomplete. Open the whole link you were given.
		</p>
	{:else}
		<p class="text-neutral-600">{intros[kind]}</p>
		<button
			type="button"
			class="rounded bg-amber-500 px-4 py-2 font-medium text-black hover:bg-amber-400 disabled:opacity-60"
			disabled={busy}
			onclick={signIn}
		>
			Sign in with Plex
		</button>
		{#if busy}
			<p class="text-sm text-neutral-600" aria-live="polite">
				Waiting for you to approve the sign-in on Plex…
			</p>
			{#if authUrl}
				<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- plex.tv, not an app route -->
				<a class="text-sm underline" href={authUrl} target="_blank" rel="noopener noreferrer">
					Open Plex to approve
				</a>
			{/if}
		{/if}
		{#if failure}
			<p role="alert" class="text-red-700">{failure}</p>
		{/if}
	{/if}
</section>
