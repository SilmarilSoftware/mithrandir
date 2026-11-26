<script lang="ts">
	import { afterNavigate, goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { signOut } from '$lib/auth';
	import AccountMenu from '$lib/components/shell/AccountMenu.svelte';
	import AppShell from '$lib/components/shell/AppShell.svelte';
	import LibrarySwitcher from '$lib/components/shell/LibrarySwitcher.svelte';
	import Toaster from '$lib/components/ui/Toaster.svelte';
	import { nav, refreshNav, selectLibrary } from '$lib/shell/nav.svelte';

	let { data, children } = $props();

	// The switcher and the review count follow every navigation, so a sync or
	// a decision shows up on the next page.
	afterNavigate(() => void refreshNav());

	const links = $derived([
		{ href: resolve('/'), label: 'Home' },
		{
			href: nav.libraryId ? resolve(`/libraries/${nav.libraryId}`) : resolve('/'),
			label: 'Library',
			match: '/libraries'
		},
		{ href: resolve('/chat'), label: 'Chat' },
		{ href: resolve('/review'), label: 'Review', badge: nav.staged }
	]);

	// Picking a library on a library page opens that library, in an open
	// chat starts a new chat in it, and on a proposal goes back to the Review
	// queue; elsewhere the page follows the selection, and a ?library= link is
	// dropped so it does not win again on reload.
	function pick(id: string) {
		selectLibrary(id);
		const url = page.url;
		if (url.pathname.startsWith('/libraries/')) {
			void goto(resolve(`/libraries/${id}`));
		} else if (url.pathname.startsWith('/chat/')) {
			void goto(resolve('/chat'));
		} else if (url.pathname.startsWith('/review/')) {
			// The open proposal belongs to the old library: show the new queue.
			void goto(resolve('/review'));
		} else if (url.searchParams.has('library')) {
			const q = new URLSearchParams(
				[...url.searchParams].filter(([key]) => key !== 'library')
			).toString();
			// eslint-disable-next-line svelte/no-navigation-without-resolve -- the current path
			void goto(q ? `${url.pathname}?${q}` : url.pathname, { replaceState: true });
		}
	}
</script>

<AppShell nav={links} current={page.url.pathname}>
	{#snippet switcher()}
		<LibrarySwitcher libraries={nav.libraries} value={nav.libraryId} onpick={pick} />
	{/snippet}
	{#snippet actions()}
		<a
			href={resolve('/settings')}
			aria-label="Settings"
			aria-current={page.url.pathname.startsWith('/settings') ? 'page' : undefined}
			class="hidden size-9 items-center justify-center rounded-full border bg-surface text-muted-fg hover:bg-raised hover:text-fg aria-[current=page]:bg-raised aria-[current=page]:text-fg md:flex"
		>
			<svg
				aria-hidden="true"
				viewBox="0 0 24 24"
				class="size-5"
				fill="none"
				stroke="currentColor"
				stroke-width="1.8"
				stroke-linecap="round"
				stroke-linejoin="round"
			>
				<circle cx="12" cy="12" r="3" />
				<path
					d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1z"
				/>
			</svg>
		</a>
		<AccountMenu name={data.user.displayName || data.user.username} onsignout={signOut} />
	{/snippet}
	{@render children()}
</AppShell>
<Toaster />
