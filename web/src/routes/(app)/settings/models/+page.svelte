<script lang="ts">
	import ModelAdmin from '#lib/components/models/ModelAdmin.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="AI models"
	description="Pick a model for each job, then manage the providers they come from."
/>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<ModelAdmin
		providers={data.providers}
		roles={data.roles}
		chatModels={data.chatModels}
		fixed={data.fixed}
		indexes={data.indexes}
		films={data.films}
	/>
{/if}
