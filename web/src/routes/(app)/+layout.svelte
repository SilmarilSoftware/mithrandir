<script lang="ts">
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import { signOut } from '$lib/auth';
	import ServerVersion from '$lib/components/ServerVersion.svelte';
	import AppShell from '$lib/components/shell/AppShell.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Toaster from '$lib/components/ui/Toaster.svelte';

	let { data, children } = $props();

	const nav = $derived([
		{ href: resolve('/libraries'), label: 'Libraries' },
		{ href: resolve('/proposals'), label: 'Review' },
		{ href: resolve('/servers'), label: 'Servers' },
		...(data.user.role === 'admin'
			? [
					{ href: resolve('/admin/users'), label: 'Users' },
					{ href: resolve('/admin/models'), label: 'Models' }
				]
			: [])
	]);
</script>

<AppShell {nav} current={page.url.pathname}>
	{#snippet account()}
		<span class="truncate text-sm font-medium" data-testid="signed-in-user">
			{data.user.displayName || data.user.username}
		</span>
		<Button variant="outline" size="sm" onclick={signOut}>Sign out</Button>
	{/snippet}
	{#snippet footer()}<ServerVersion />{/snippet}
	{@render children()}
</AppShell>
<Toaster />
