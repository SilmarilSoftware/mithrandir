<script lang="ts">
	import Button from '$lib/components/ui/Button.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import ModelPicker from './ModelPicker.svelte';
	import {
		canEmbed,
		jobs,
		servesRole,
		suggestedEmbedModel,
		testHealth,
		typeLabel,
		type Health,
		type ModelSettings,
		type Role
	} from './settings.svelte';

	// One job's card: what it does, its provider and model, and whether that
	// model works. A pick saves at once and says so, so there is no Save button
	// to miss. The search index's health comes from the page; Chat and
	// Auto-categorize check theirs with a provider test on request, because a
	// test is a model call that may cost money.
	let { settings, role, index }: { settings: ModelSettings; role: Role; index?: Health } = $props();

	// svelte-ignore state_referenced_locally
	let providerId = $state(role.providerId ?? '');
	// svelte-ignore state_referenced_locally
	let model = $state(role.model ?? '');
	// svelte-ignore state_referenced_locally
	let savedModel = $state(role.model ?? '');
	let status = $state<'' | 'saving' | 'saved' | 'pick'>('');
	let failure = $state('');
	let checked = $state<Health | 'checking' | undefined>();
	const job = $derived(jobs[role.role]);
	const embed = $derived(role.role === 'embed');
	const provider = $derived(settings.provider(providerId));
	const cannotEmbed = $derived(embed && provider !== undefined && !canEmbed(provider.type));

	const health = $derived.by((): Health | 'checking' | undefined => {
		if (!savedModel) return { tone: 'quiet', text: 'No model picked' };
		if (role.role === 'embed') return index;
		return checked;
	});
	const dot = { good: 'bg-success', bad: 'bg-danger', quiet: 'bg-muted-fg' };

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
		if (!failure) {
			savedModel = picked;
			checked = undefined;
		}
	}

	async function check() {
		if (role.role === 'embed') return;
		const r = role.role;
		checked = 'checking';
		checked = testHealth(r, await settings.test(providerId, savedModel));
	}
</script>

<form
	aria-label="{job.label} job"
	class="flex flex-col gap-3 rounded-lg border bg-surface p-5"
	onsubmit={(e) => e.preventDefault()}
>
	<div class="flex flex-col gap-1">
		<h4 class="text-lg font-semibold">{job.label}</h4>
		<p class="text-sm text-muted-fg">{job.what}</p>
	</div>
	<Field label="Provider">
		<Select value={providerId} onchange={(e) => pickProvider(e.currentTarget.value)} required>
			<option value="" disabled>Pick a provider</option>
			{#each settings.providers as p (p.id)}
				<option value={p.id} disabled={!servesRole(p, role.role)}>
					{p.name}{embed && !canEmbed(p.type)
						? ' (no embedding models)'
						: servesRole(p, role.role)
							? ''
							: ' (search index only)'}
				</option>
			{/each}
		</Select>
	</Field>
	<ModelPicker
		{settings}
		{providerId}
		{embed}
		hint={embed ? `Suggested: ${suggestedEmbedModel} (ollama pull ${suggestedEmbedModel}).` : ''}
		bind:value={model}
		onpick={save}
	/>
	<p aria-live="polite" class="min-h-5 text-sm">
		{#if cannotEmbed}
			<span class="text-danger">
				{typeLabel(provider!.type)} has no embedding models. Pick Ollama or OpenAI for the search index.
			</span>
		{:else if failure}
			<span role="alert" class="text-danger">{failure}</span>
		{:else if status === 'saving'}
			<span class="text-muted-fg">Saving…</span>
		{:else if status === 'saved'}
			<span class="text-success">✓ Saved. {job.label} now uses {model}.</span>
		{:else if status === 'pick'}
			<span class="text-muted-fg">Pick a model to save.</span>
		{/if}
	</p>
	<!-- Setup has no index summary, so its Search index card leaves the line out. -->
	{#if health || !embed}
		<div class="mt-auto flex min-h-8 flex-wrap items-center gap-2 text-sm">
			<span role="status" aria-label="{job.label} health" class="flex items-center gap-2">
				{#if health === 'checking'}
					<span aria-hidden="true" class="size-2 rounded-full bg-muted-fg"></span>Checking…
				{:else if health}
					<span aria-hidden="true" class="size-2 shrink-0 rounded-full {dot[health.tone]}"></span>
					{health.text}
				{:else}
					<span aria-hidden="true" class="size-2 rounded-full bg-muted-fg"></span>Not checked yet
				{/if}
			</span>
			{#if !embed && savedModel && health !== 'checking'}
				<Button size="sm" variant="outline" onclick={check}>
					{health ? 'Check again' : 'Check'}
				</Button>
			{/if}
		</div>
	{/if}
</form>
