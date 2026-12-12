<script lang="ts">
	import Button from '#lib/components/ui/Button.svelte';
	import Field from '#lib/components/ui/Field.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import {
		capabilitySummary,
		presetFor,
		sameHost,
		tierFor,
		type ModelSettings,
		type Preset,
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
	let presets = $state<Preset[]>([]);
	let presetId = $state('');
	let type = $state(start?.type ?? 'ollama');
	let name = $state(start?.name ?? '');
	let baseUrl = $state(start?.baseUrl ?? '');
	// The host the stored key was entered for.
	let keyUrl = $state(start?.baseUrl ?? '');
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

	const preset = $derived(presets.find((p) => p.id === presetId));
	// A local host's hardware tier, read from the context window it sets.
	const tiers = $derived(preset?.tiers ?? []);
	const tier = $derived(tierFor(tiers, Number(caps.contextTokens) || 0));
	const tierHint = $derived.by(() => {
		const s = tier?.suggested;
		if (!tier || !s?.chat) return '';
		const models =
			s.chat === s.categorize
				? `${s.chat} for Chat and Auto-categorize`
				: `${s.chat} for Chat and ${s.categorize} for Auto-categorize`;
		return `Suggests ${models}, with a ${tier.contextTokens / 1024}k-token context window.`;
	});
	// A new provider shows its fields once a host is picked.
	const picked = $derived(Boolean(start || preset));
	const local = $derived(type === 'ollama' || preset?.id === 'custom');
	const needsUrl = $derived(type === 'ollama' || type === 'openai_compatible');
	const keyRequired = $derived(Boolean(preset?.keyRequired));
	// Saving with another host drops the stored key, so it must be entered again.
	const keyKept = $derived(Boolean(provider?.apiKeySet) && sameHost(baseUrl, keyUrl));

	// svelte-ignore state_referenced_locally
	settings.presets().then((list) => {
		presets = list;
		if (!start) return;
		const match = presetFor(start, list);
		presetId = match.id;
		// A cloud provider saved with an empty base URL uses the preset's.
		if (!baseUrl && match.type === start.type) baseUrl = keyUrl = match.baseUrl;
	});

	// Picking a host fills in its endpoint, name and what its models support.
	function pick(id: string) {
		const prev = preset;
		const next = presets.find((p) => p.id === id);
		presetId = id;
		if (!next) return;
		type = next.type;
		baseUrl = next.baseUrl;
		if (!name.trim() || name === prev?.name) name = next.id === 'custom' ? '' : next.name;
		caps = { ...next.capabilities };
		// A local host starts on the smallest tier.
		if (next.tiers?.length) caps.contextTokens = next.tiers[0].contextTokens;
	}

	function pickTier(id: string) {
		const t = tiers.find((t) => t.id === id);
		if (t) caps.contextTokens = t.contextTokens;
	}

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		// Input binds through `...rest`, so Svelte does not coerce number fields.
		const capabilities = { ...caps, contextTokens: Number(caps.contextTokens) || 0 };
		const body: ProviderBody = { type, name, baseUrl, capabilities };
		if (removeKey && keyKept) body.apiKey = '';
		else if (apiKey) body.apiKey = apiKey;
		saving = true;
		failure = await settings.save(body, provider?.id);
		saving = false;
		if (!failure) ondone();
	}

	const keyHint = $derived(
		keyKept
			? 'A key is stored. Leave empty to keep it.'
			: provider?.apiKeySet
				? 'The base URL points at another host, so the stored key will be removed. Enter the key again.'
				: keyRequired
					? `${preset?.name ?? 'This provider'} needs an API key.`
					: 'Optional for local servers.'
	);
	const urlHint = $derived(
		preset?.note ??
			(needsUrl
				? 'Where the model server listens.'
				: "The provider's own endpoint. Change it only to go through a proxy.")
	);
</script>

<form class="flex flex-col gap-3" onsubmit={submit}>
	{#if failure}<p role="alert" class="text-sm text-danger">{failure}</p>{/if}
	<Field label="Provider">
		<Select value={presetId} onchange={(e) => pick(e.currentTarget.value)} required={!start}>
			<option value="" disabled>Pick where your models run</option>
			{#each presets as p (p.id)}
				<option value={p.id} disabled={!p.supported}>
					{p.name}{p.supported ? '' : ' (coming later)'}
				</option>
			{/each}
		</Select>
	</Field>
	{#if picked}
		<Field label="Name"><Input bind:value={name} required maxlength={100} /></Field>
		<Field label="Base URL" hint={urlHint}>
			<Input
				bind:value={baseUrl}
				type="url"
				required={needsUrl}
				placeholder={local ? 'http://ollama:11434' : ''}
			/>
		</Field>
		{#if tier}
			<Field label="Hardware" hint={tierHint}>
				<Select value={tier.id} onchange={(e) => pickTier(e.currentTarget.value)}>
					{#each tiers as t (t.id)}<option value={t.id}>{t.label}</option>{/each}
				</Select>
			</Field>
		{/if}
		<Field label="API key" hint={keyHint}>
			<Input
				bind:value={apiKey}
				type="password"
				autocomplete="off"
				disabled={removeKey && keyKept}
				required={keyRequired && !keyKept}
			/>
		</Field>
		{#if keyKept && !keyRequired}
			<label class="flex items-center gap-2 text-sm">
				<input type="checkbox" bind:checked={removeKey} /> Remove the stored key
			</label>
		{/if}
		<details class="rounded-md border px-3 py-2 text-sm">
			<summary class="cursor-pointer">
				<span class="font-medium">What the model supports:</span>
				<span class="text-muted-fg">
					{capabilitySummary({ ...caps, contextTokens: Number(caps.contextTokens) || 0 })}
				</span>
			</summary>
			<fieldset class="mt-3 flex flex-col gap-2">
				<legend class="sr-only">What the model supports</legend>
				<p class="text-xs text-muted-fg">
					Filled in for {preset?.name ?? 'this provider'}. Change them if your model differs, or use
					Test to check.
				</p>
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
		</details>
	{/if}
	<div class="flex justify-end gap-2">
		<Button variant="outline" onclick={ondone}>Cancel</Button>
		<Button type="submit" disabled={saving || !picked}>Save provider</Button>
	</div>
</form>
