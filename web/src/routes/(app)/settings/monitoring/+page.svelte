<script lang="ts">
	import MetricsSettings from '#lib/components/monitoring/MetricsSettings.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="Monitoring"
	description="Let Prometheus read how Mithrandir is doing: requests, jobs, model calls and the search index."
/>
{#if data.settings}
	<MetricsSettings settings={data.settings} />
{:else}
	<ErrorState message={data.failure} />
{/if}
