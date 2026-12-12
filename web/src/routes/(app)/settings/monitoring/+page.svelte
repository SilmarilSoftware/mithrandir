<script lang="ts">
	import DatabaseSpace from '$lib/components/monitoring/DatabaseSpace.svelte';
	import MetricsSettings from '$lib/components/monitoring/MetricsSettings.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="Monitoring"
	description="See how Mithrandir is doing: let Prometheus read its requests, jobs, model calls and search index, and check the size of its database."
/>
<div class="flex flex-col gap-6">
	{#if data.settings}
		<MetricsSettings settings={data.settings} />
	{:else}
		<ErrorState message={data.failure} />
	{/if}
	{#if data.database}
		<DatabaseSpace space={data.database} />
	{/if}
</div>
