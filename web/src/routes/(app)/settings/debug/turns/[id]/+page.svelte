<script lang="ts">
	import TurnDebug from '#lib/components/chat/TurnDebug.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="Prompt debug"
	description="What one chat turn sent to the model. Only your last few turns are kept."
/>
{#if data.debug}
	<TurnDebug debug={data.debug} />
{:else}
	<ErrorState message={data.failure} />
{/if}
