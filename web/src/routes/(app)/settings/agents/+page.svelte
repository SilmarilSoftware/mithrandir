<script lang="ts">
	import { page } from '$app/state';
	import AgentTokens from '#lib/components/agents/AgentTokens.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';

	let { data } = $props();

	// The address an agent reaches Mithrandir's tools at: this page's own.
	const endpoint = $derived(new URL('/mcp', page.url.origin).href);
</script>

<PageHeader
	title="Agents"
	description="Let an AI agent you run, such as Claude Code or Cursor, search your libraries and send proposals to Review. An agent never changes Plex: you still approve everything in Review."
/>
{#if data.tokens}
	<AgentTokens tokens={data.tokens} {endpoint} />
{:else}
	<ErrorState message={data.failure} />
{/if}
