<script lang="ts">
	import Button from '$lib/components/ui/Button.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import {
		providerTypes,
		type ModelSettings,
		type Provider,
		type ProviderBody
	} from './settings.svelte';

	let {
		settings,
		provider,
		ondone
	}: { settings: ModelSettings; provider?: Provider; ondone: () => void } = $props();

	// A draft of the form; the stored key is never known here, only whether one is set.
	// svelte-ignore state_referenced_locally
	const start = provider;
	let type = $state(start?.type ?? 'ollama');
	let name = $state(start?.name ?? '');
	let baseUrl = $state(start?.baseUrl ?? '');
	let apiKey = $state('');
	let removeKey = $state(false);
	let caps = $state({
		...(start?.capabilities ?? {
			tools: true,
			jsonSchema: false,
			streaming: false,
			contextTokens: 0
		})
	});
	let failure = $state('');
	let saving = $state(false);

	const needsUrl = $derived(providerTypes.find((t) => t.value === type)?.needsUrl ?? false);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		// Input binds through `...rest`, so Svelte does not coerce number fields.
		const capabilities = { ...caps, contextTokens: Number(caps.contextTokens) || 0 };
		const body: ProviderBody = { type, name, baseUrl, capabilities };
		if (removeKey) body.apiKey = '';
		else if (apiKey) body.apiKey = apiKey;
		saving = true;
		failure = await settings.save(body, provider?.id);
		saving = false;
		if (!failure) ondone();
	}
</script>

<form class="flex flex-col gap-3" onsubmit={submit}>
	{#if failure}<p role="alert" class="text-sm text-danger">{failure}</p>{/if}
	<Field label="Type">
		<Select bind:value={type}>
			{#each providerTypes as t (t.value)}<option value={t.value}>{t.label}</option>{/each}
		</Select>
	</Field>
	<Field label="Name"><Input bind:value={name} required maxlength={100} /></Field>
	<Field
		label="Base URL"
		hint={needsUrl
			? 'Where the model server listens.'
			: "Leave empty for the provider's own endpoint."}
	>
		<Input bind:value={baseUrl} type="url" required={needsUrl} placeholder="http://ollama:11434" />
	</Field>
	<Field
		label="API key"
		hint={provider?.apiKeySet
			? 'A key is stored. Leave empty to keep it.'
			: 'Optional for local servers.'}
	>
		<Input bind:value={apiKey} type="password" autocomplete="off" disabled={removeKey} />
	</Field>
	{#if provider?.apiKeySet}
		<label class="flex items-center gap-2 text-sm">
			<input type="checkbox" bind:checked={removeKey} /> Remove the stored key
		</label>
	{/if}
	<fieldset class="flex flex-col gap-2 text-sm">
		<legend class="mb-1 font-medium">What the model supports</legend>
		<label class="flex items-center gap-2">
			<input type="checkbox" bind:checked={caps.tools} /> Tool calling
		</label>
		<label class="flex items-center gap-2">
			<input type="checkbox" bind:checked={caps.jsonSchema} /> JSON schema output
		</label>
		<label class="flex items-center gap-2">
			<input type="checkbox" bind:checked={caps.streaming} /> Streaming
		</label>
		<Field label="Context window (tokens, 0 if unknown)">
			<Input bind:value={caps.contextTokens} type="number" min={0} />
		</Field>
	</fieldset>
	<div class="flex justify-end gap-2">
		<Button variant="outline" onclick={ondone}>Cancel</Button>
		<Button type="submit" disabled={saving}>Save provider</Button>
	</div>
</form>
