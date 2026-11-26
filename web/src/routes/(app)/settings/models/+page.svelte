<script lang="ts">
	import ModelAdmin from '$lib/components/models/ModelAdmin.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="AI models"
	description="Connect model providers, test them and pick a model for each job."
/>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<ModelAdmin providers={data.providers} roles={data.roles} />
{/if}
