<script lang="ts">
	import { afterNavigate } from '$app/navigation';
	import { navigating, page } from '$app/state';
	import { signOut } from '#lib/auth.ts';
	import AccountMenu from '#lib/components/shell/AccountMenu.svelte';
	import DemoBanner from '#lib/components/demo/DemoBanner.svelte';
	import DemoRefusal from '#lib/components/demo/DemoRefusal.svelte';
	import AppShell from '#lib/components/shell/AppShell.svelte';
	import Toaster from '#lib/components/ui/Toaster.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { nav, refreshNav } from '#lib/shell/nav.svelte.ts';
	import { mainPlaces } from '#lib/shell/routes.ts';

	let { data, children } = $props();

	// The review count follows every navigation, so a decision shows up on
	// the next page.
	afterNavigate(() => void refreshNav());

	const links = $derived(mainPlaces(nav.staged));
</script>

<AppShell nav={links} current={page.url.pathname} loading={navigating.to !== null}>
	{#snippet notice()}
		{#if session.demo}<DemoBanner demo={session.demo} />{/if}
	{/snippet}
	{#snippet actions()}
		<AccountMenu name={data.user.displayName || data.user.username} onsignout={signOut} />
	{/snippet}
	<!-- A fresh public demo has new everything: redraw the page for it. -->
	{#key session.demo?.resetsAt}
		{@render children()}
	{/key}
</AppShell>
<Toaster />
<DemoRefusal />
