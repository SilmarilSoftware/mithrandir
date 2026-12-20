<script lang="ts">
	import ActivityList from '#lib/components/activity/ActivityList.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="Activity"
	description="Every change Mithrandir made to your collections and playlists, newest first."
/>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<ActivityList
		entries={data.entries}
		next={data.next}
		libraries={data.libraries}
		mediaTypes={data.mediaTypes}
	/>
{/if}
