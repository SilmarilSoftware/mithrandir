<script lang="ts">
	import { afterNavigate } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { signOut } from '$lib/auth';
	import AccountMenu from '$lib/components/shell/AccountMenu.svelte';
	import AppShell from '$lib/components/shell/AppShell.svelte';
	import Toaster from '$lib/components/ui/Toaster.svelte';
	import { nav, refreshNav } from '$lib/shell/nav.svelte';

	let { data, children } = $props();

	// The review count follows every navigation, so a decision shows up on
	// the next page.
	afterNavigate(() => void refreshNav());

	const links = $derived([
		{ href: resolve('/'), label: 'Home' },
		{ href: resolve('/libraries'), label: 'Library' },
		{ href: resolve('/chat'), label: 'Chat' },
		{ href: resolve('/review'), label: 'Review', badge: nav.staged }
	]);
</script>

<AppShell nav={links} current={page.url.pathname}>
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
