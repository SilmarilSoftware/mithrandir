<script lang="ts">
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';
	import RangePicker from '#lib/components/usage/RangePicker.svelte';
	import UsageReport from '#lib/components/usage/UsageReport.svelte';
	import UsageRetention from '#lib/components/usage/UsageRetention.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="Usage"
	description="How people use this Mithrandir, counted from its own database. Nothing here is sent anywhere."
>
	{#snippet actions()}<RangePicker days={data.days} />{/snippet}
</PageHeader>
<div class="flex flex-col gap-6">
	{#if data.report}
		<UsageReport report={data.report} />
	{:else}
		<ErrorState message={data.failure} />
	{/if}
	{#if data.settings}
		<UsageRetention retentionDays={data.settings.retentionDays} />
	{/if}
</div>
