<script lang="ts">
	import { ModelSettings } from '#lib/components/models/settings.svelte.ts';
	import SetupFlowView from '#lib/components/onboarding/SetupFlow.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';
	import { SetupFlow } from '#lib/onboarding/flow.svelte.ts';

	let { data } = $props();

	// svelte-ignore state_referenced_locally
	const flow = new SetupFlow({
		...data,
		models: data.models
			? new ModelSettings(data.models.providers, data.models.roles, data.models.fixed)
			: null
	});
	const name = $derived(data.user.displayName || data.user.username);
</script>

<PageHeader
	title="Welcome, {name}"
	description="A few steps get Mithrandir ready to organise your libraries. You can change all of it later."
/>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<SetupFlowView {flow} />
{/if}
