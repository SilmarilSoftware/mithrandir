<script lang="ts">
	import Field from '$lib/components/ui/Field.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import ModelPicker from './ModelPicker.svelte';
	import {
		canEmbed,
		roleLabels,
		suggestedEmbedModel,
		typeLabel,
		type ModelSettings,
		type Role
	} from './settings.svelte';

	// One role's provider and model. A pick saves at once and says so beside
	// the row, so there is no separate Save button to miss.
	let { settings, role }: { settings: ModelSettings; role: Role } = $props();

	// svelte-ignore state_referenced_locally
	let providerId = $state(role.providerId ?? '');
	// svelte-ignore state_referenced_locally
	let model = $state(role.model ?? '');
	let status = $state<'' | 'saving' | 'saved' | 'pick'>('');
	let failure = $state('');
	const label = $derived(roleLabels[role.role]);
	const embed = $derived(role.role === 'embed');
	const provider = $derived(settings.provider(providerId));
	const cannotEmbed = $derived(embed && provider !== undefined && !canEmbed(provider.type));

	function pickProvider(id: string) {
		providerId = id;
		model = '';
		failure = '';
		status = 'pick';
	}

	async function save(picked: string) {
		if (!providerId || !picked || cannotEmbed) return;
		status = 'saving';
		failure = await settings.assign(role.role, providerId, picked);
		status = failure ? '' : 'saved';
	}
</script>

<form
	aria-label="{label} role"
	class="flex flex-col gap-1 border-t pt-3 first-of-type:border-t-0"
	onsubmit={(e) => e.preventDefault()}
>
	<div class="flex flex-wrap items-start gap-3">
		<span class="w-24 pt-7 font-medium">{label}</span>
		<div class="min-w-40 flex-1">
			<Field label="Provider">
				<Select value={providerId} onchange={(e) => pickProvider(e.currentTarget.value)} required>
					<option value="" disabled>Pick a provider</option>
					{#each settings.providers as p (p.id)}
						<option value={p.id} disabled={embed && !canEmbed(p.type)}>
							{p.name}{embed && !canEmbed(p.type) ? ' (no embedding models)' : ''}
						</option>
					{/each}
				</Select>
			</Field>
		</div>
		<div class="min-w-40 flex-1">
			<ModelPicker
				{settings}
				{providerId}
				{embed}
				hint={embed
					? `Suggested: ${suggestedEmbedModel} (ollama pull ${suggestedEmbedModel}).`
					: ''}
				bind:value={model}
				onpick={save}
			/>
		</div>
	</div>
	<p aria-live="polite" class="min-h-5 text-sm sm:pl-27">
		{#if cannotEmbed}
			<span class="text-danger">
				{typeLabel(provider!.type)} has no embedding models. Pick Ollama or OpenAI for Embed.
			</span>
		{:else if failure}
			<span role="alert" class="text-danger">{failure}</span>
		{:else if status === 'saving'}
			<span class="text-muted-fg">Saving…</span>
		{:else if status === 'saved'}
			<span class="text-success">✓ Saved. {label} now uses {model}.</span>
		{:else if status === 'pick'}
			<span class="text-muted-fg">Pick a model to save.</span>
		{/if}
	</p>
</form>
