<script lang="ts">
	import { resolve } from '$app/paths';
	import OutputView from '$lib/components/outputs/OutputView.svelte';
	import BackLink from '$lib/components/shell/BackLink.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';

	let { data } = $props();
</script>

<BackLink
	href={resolve(`/libraries/${data.libraryId}/outputs`)}
	label="Your collections and playlists"
/>
{#if data.output}
	<OutputView output={data.output} />
{:else}
	<ErrorState message={data.failure} />
{/if}
