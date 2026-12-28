<script lang="ts">
	import Button from '#lib/components/ui/Button.svelte';
	import Dialog from '#lib/components/ui/Dialog.svelte';
	import ChatModelList from './ChatModelList.svelte';
	import JobCard from './JobCard.svelte';
	import ProviderForm from './ProviderForm.svelte';
	import {
		fixInProvider,
		sharedFailures,
		type Health,
		type ModelSettings,
		type Provider
	} from './settings.svelte';

	// Every job's model picks, one full-width row each, in one panel. Setup and
	// Settings › AI models both use it, so the layout changes here once. On
	// Settings, where the chat models are loaded, Chat is the list of models
	// people can pick; setup picks one chat model like the other jobs. When
	// every checked job on a provider fails for the same reason, the reason
	// shows once above the jobs instead of in each one.
	let { settings, index, films }: { settings: ModelSettings; index?: Health; films?: number } =
		$props();

	const shared = $derived(sharedFailures(settings.checks));
	let editing = $state<Provider | undefined>();
	let editOpen = $state(false);
	const edit = (p: Provider) => ((editing = p), (editOpen = true));
</script>

{#each shared as f (f.providerId)}
	{const p = $derived(settings.provider(f.providerId))}
	<div
		role="alert"
		class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-danger p-4 text-sm"
	>
		<p class="text-danger">{f.check.reason}</p>
		{#if p && !settings.fixed && fixInProvider(f.check)}
			<Button size="sm" variant="outline" onclick={() => edit(p)}>Edit provider</Button>
		{/if}
	</div>
{/each}
<div class="flex flex-col divide-y rounded-lg border bg-surface">
	{#each settings.roles as role (role.role)}
		{#if role.role === 'chat' && settings.chatModels}
			<ChatModelList {settings} />
		{:else}
			<JobCard
				{settings}
				{role}
				{index}
				{films}
				shared={shared.some((f) => f.providerId === role.providerId)}
				onedit={edit}
			/>
		{/if}
	{/each}
</div>

<Dialog bind:open={editOpen} title="Edit {editing?.name ?? ''}">
	{#if editing}
		{#key editing.id}
			<ProviderForm {settings} provider={editing} ondone={() => (editOpen = false)} />
		{/key}
	{/if}
</Dialog>
