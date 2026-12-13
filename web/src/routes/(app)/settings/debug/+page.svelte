<script lang="ts">
	import ChatDebugSettings from '#lib/components/chat/ChatDebugSettings.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="Debug"
	description="See what Mithrandir sent to the model when an answer looks wrong."
/>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<ChatDebugSettings enabled={data.enabled} snapshots={data.snapshots} />
{/if}
