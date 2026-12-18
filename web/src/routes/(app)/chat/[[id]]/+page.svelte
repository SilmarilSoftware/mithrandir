<script lang="ts">
	import { resolve } from '$app/paths';
	import ChatWorkspace from '#lib/components/chat/ChatWorkspace.svelte';
	import EmptyState from '#lib/components/shell/EmptyState.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

{#if data.failure}
	<ErrorState message={data.failure} />
{:else if !data.libraries.length}
	<PageHeader title="Chat" />
	<EmptyState title="No libraries yet">
		<a href={resolve('settings/servers')} class="underline">Connect a Plex server</a> and sync a library
		first.
	</EmptyState>
{:else}
	<ChatWorkspace
		conversationId={data.conversationId}
		libraries={data.libraries}
		ownedConnections={data.ownedConnections}
		wanted={data.wanted}
		prompt={data.prompt}
		debug={data.debug}
		models={data.models}
		admin={data.admin}
	/>
{/if}
