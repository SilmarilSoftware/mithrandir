<script lang="ts">
	import Button from '$lib/components/ui/Button.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import ModelPicker from './ModelPicker.svelte';
	import {
		canEmbed,
		isBuiltin,
		jobs,
		servesRole,
		suggestedEmbedModel,
		testHealth,
		typeLabel,
		type Health,
		type ModelSettings,
		type Role
	} from './settings.svelte';

	// One job's row: what it does, its provider and model, and whether that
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
	// With nothing to say, the line takes no room but stays, so a screen reader
	// still hears what a pick does. It sits below the grid, whose gap would
	// otherwise leave room for it.
	const noted = $derived(cannotEmbed || !!failure || status !== '');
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

<!--
	One row: the job and whether its model works, then Provider and Model side by
	side, then what the last pick did. The row's own width, not the window's,
	picks the layout: stacked on a phone, the job on top in the setup step, and
	the job in a column on the left on the wider Settings page.
-->
<form aria-label="{job.label} job" class="@container p-5" onsubmit={(e) => e.preventDefault()}>
	<div class="grid gap-x-6 gap-y-3 @xl:grid-cols-2 @3xl:grid-cols-[14rem_1fr_1fr]">
		<!-- Health sits after the description, except top right when the job is on top. -->
		<div
			class="grid content-start items-center gap-x-4 gap-y-1 @xl:col-span-2 @xl:grid-cols-[1fr_auto] @3xl:col-span-1 @3xl:row-span-2 @3xl:grid-cols-1"
		>
			<h4 class="text-lg font-semibold">{job.label}</h4>
			<!-- Setup has no index summary, so its Search index row leaves the health out. -->
			{#if health || !embed}
				<div
					class="order-last flex min-h-8 items-center gap-3 text-sm @xl:order-none @3xl:order-last"
				>
					<span role="status" aria-label="{job.label} health" class="flex items-center gap-2">
						{#if health === 'checking'}
							<span aria-hidden="true" class="size-2 rounded-full bg-muted-fg"></span>Checking…
						{:else if health}
							<span aria-hidden="true" class="size-2 shrink-0 rounded-full {dot[health.tone]}"
							></span>
							{health.text}
						{:else}
							<span aria-hidden="true" class="size-2 rounded-full bg-muted-fg"></span>Not checked
							yet
						{/if}
					</span>
					{#if !embed && savedModel && health !== 'checking'}
						<Button size="sm" variant="outline" onclick={check}>
							{health ? 'Check again' : 'Check'}
						</Button>
					{/if}
				</div>
			{/if}
			<p class="text-sm text-muted-fg @xl:col-span-2 @3xl:col-span-1">{job.what}</p>
		</div>
		<Field label="Provider">
			<Select value={providerId} onchange={(e) => pickProvider(e.currentTarget.value)} required>
				<option value="" disabled>Pick a provider</option>
				{#each settings.providers as p (p.id)}
					<option value={p.id} disabled={!servesRole(p, role.role)}>
						{p.name}{embed && !canEmbed(p.type)
							? ' (no embedding models)'
							: !servesRole(p, role.role)
								? ' (search index only)'
								: embed && isBuiltin(p)
									? ', the default'
									: ''}
					</option>
				{/each}
			</Select>
		</Field>
		<ModelPicker
			{settings}
			{providerId}
			{embed}
			hint={!embed
				? ''
				: isBuiltin(provider)
					? 'The default. It runs inside Mithrandir, so nothing leaves your server.'
					: `Suggested: ${suggestedEmbedModel} (ollama pull ${suggestedEmbedModel}).`}
			bind:value={model}
			onpick={save}
		/>
	</div>
	<p aria-live="polite" class="text-sm @3xl:pl-[calc(14rem+1.5rem)] {noted ? 'mt-3' : ''}">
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
</form>
