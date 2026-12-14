<script lang="ts">
	// Mockups for admin-approved chat models. Not for merge.
	// ?v=admin-a|admin-b|chat-a|chat-b &state=welcome|menu|convo|convomenu &add=1 &admin=1
	import { page } from '$app/state';
	import AccountMenu from '#lib/components/shell/AccountMenu.svelte';
	import AppShell from '#lib/components/shell/AppShell.svelte';
	import { mainPlaces, settingsPages } from '#lib/shell/routes.ts';
	import Admin from './Admin.svelte';
	import Chat from './Chat.svelte';

	const q = page.url.searchParams;
	const v = q.get('v') ?? 'admin-a';
	const variant = (v.endsWith('-b') ? 'b' : 'a') as 'a' | 'b';
	const state = (q.get('state') ?? 'welcome') as 'welcome' | 'menu' | 'convo' | 'convomenu';
	const settings = v.startsWith('admin');
</script>

<AppShell nav={mainPlaces(2)} current={settings ? '/settings/models' : '/chat'}>
	{#snippet actions()}
		<AccountMenu name="Mike" onsignout={() => {}} />
	{/snippet}
	{#if settings}
		<div class="flex flex-col gap-6 md:grid md:grid-cols-[12rem_1fr] md:gap-10">
			<div class="flex min-w-0 flex-col gap-3">
				<h1 class="text-3xl font-bold tracking-tight">Settings</h1>
				<nav aria-label="Settings" class="flex gap-1 overflow-x-auto md:flex-col">
					{#each settingsPages as p (p.path)}
						<a
							href="#{p.path}"
							aria-current={p.path === '/settings/models' ? 'page' : undefined}
							class="shrink-0 rounded-full px-3 py-2 text-sm text-muted-fg hover:bg-raised hover:text-fg aria-[current=page]:bg-raised aria-[current=page]:font-semibold aria-[current=page]:text-fg md:rounded-md"
						>
							{p.label}
						</a>
					{/each}
				</nav>
			</div>
			<div class="min-w-0"><Admin v={variant} add={q.get('add') === '1'} /></div>
		</div>
	{:else}
		<Chat v={variant} {state} admin={q.get('admin') === '1'} />
	{/if}
</AppShell>
