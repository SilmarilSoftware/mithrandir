<script lang="ts">
	import { resolve } from '$app/paths';
	import Film from '$lib/components/library/Film.svelte';
	import BackLink from '$lib/components/shell/BackLink.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';

	let { data } = $props();
</script>

<BackLink href={resolve(`/libraries/${data.libraryId}`)} label="Back to the library" />
{#if data.item}
	<Film item={data.item} />
{:else}
	<ErrorState message={data.failure} />
{/if}
