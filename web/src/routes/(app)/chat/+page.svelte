<script lang="ts">
	import { resolve } from '$app/paths';
	import ChatWorkspace from '$lib/components/chat/ChatWorkspace.svelte';
	import EmptyState from '$lib/components/shell/EmptyState.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';
	import { nav } from '$lib/shell/nav.svelte';

	let { data } = $props();

	// The top bar's switcher changes the library this page talks to.
	const id = $derived(nav.libraryId || data.id);
	const title = $derived(data.libraries.find((l) => l.id === id)?.title ?? 'Library');
</script>

{#if data.failure}
	<ErrorState message={data.failure} />
{:else if !id}
	<PageHeader title="Chat" />
	<EmptyState title="No libraries yet">
		<a href={resolve('/settings/servers')} class="underline">Connect a Plex server</a> and sync a library
		first.
	</EmptyState>
{:else}
	<PageHeader title={`Chat: ${title}`} />
	{#key id}
		<ChatWorkspace libraryId={id} />
	{/key}
{/if}
