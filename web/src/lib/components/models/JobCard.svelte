<script lang="ts">
	import Button from '#lib/components/ui/Button.svelte';
	import Field from '#lib/components/ui/Field.svelte';
	import Select from '#lib/components/ui/Select.svelte';
	import ModelPicker from './ModelPicker.svelte';
	import {
		canEmbed,
		cloudEmbedCost,
		builtinIndexTime,
		builtinSlowFilms,
		isBuiltin,
		jobs,
		servesRole,
		fixInProvider,
		suggestedEmbedModel,
		typeLabel,
		type CheckedRole,
		type Health,
		type ModelSettings,
		type Provider,
		type Role
	} from './settings.svelte';

	// One job's row: what it does, its provider and model, and whether that
	// model works. A pick saves at once and says so, so there is no Save button
	// to miss. The search index's health comes from the page; Chat and
	// Auto-categorize check theirs with a provider test on request, because a
	// test is a model call that may cost money. films is how many films the
	// enabled libraries hold, for the cost of a cloud embedding model. shared
	// means the list already says, once for the provider, why this job's
	// check failed; onedit opens the provider to fix a rejected key.
	let {
		settings,
		role,
		index,
		films = 0,
		shared = false,
		onedit
	}: {
		settings: ModelSettings;
		role: Role;
		index?: Health;
		films?: number;
		shared?: boolean;
		onedit?: (p: Provider) => void;
	} = $props();

	// svelte-ignore state_referenced_locally
	let providerId = $state(role.providerId ?? '');
	// svelte-ignore state_referenced_locally
	let model = $state(role.model ?? '');
	// svelte-ignore state_referenced_locally
	let savedModel = $state(role.model ?? '');
	// svelte-ignore state_referenced_locally
	let savedProviderId = $state(role.providerId ?? '');
	let status = $state<'' | 'saving' | 'saved' | 'pick'>('');
	let failure = $state('');
	const job = $derived(jobs[role.role]);
	const embed = $derived(role.role === 'embed');
	// A huge library takes the builtin model hours, so point at a faster one.
	const builtinHint = $derived(
		'The default. It runs inside Mithrandir, so nothing leaves your server.' +
			(films >= builtinSlowFilms
				? ` Your ${films.toLocaleString('en-US')} films take it about ${builtinIndexTime(films)} to index on a 4-core server; an embedding model on Ollama or a cloud provider is much faster.`
				: '')
	);
	const provider = $derived(settings.provider(providerId));
	const cannotEmbed = $derived(embed && provider !== undefined && !canEmbed(provider.type));
	// For Embed, the built-in default comes first in the provider list.
	const providers = $derived(
		embed
			? [...settings.providers].sort((a, b) => Number(isBuiltin(b)) - Number(isBuiltin(a)))
			: settings.providers
	);

	// A cloud embedding model on a provider the admin already has, by provider
	// ID. The first one is offered as a one-click switch unless Embed uses it.
	let cloud = $state<Record<string, string>>({});
	$effect(() => {
		if (!embed || settings.fixed) return;
		void settings.providers.length;
		settings.cloudEmbeds().then((c) => (cloud = c));
	});
	const offer = $derived.by(() => {
		const p = providers.find((p) => cloud[p.id]);
		if (!p || (savedProviderId === p.id && savedModel === cloud[p.id])) return undefined;
		return { provider: p, model: cloud[p.id] };
	});

	// The server's suggested model for a job with none picked yet, offered as
	// a one-click pick. A picked model is never replaced or suggested over.
	let suggested = $state<{ provider: Provider; model: string }>();
	$effect(() => {
		suggested = undefined;
		if (savedModel || settings.fixed) return;
		const id = providerId;
		void settings.providers.length;
		settings.suggestion(role.role, id).then((s) => {
			if (id === providerId && !savedModel) suggested = s;
		});
	});

	const checked = $derived(embed ? undefined : settings.checks[role.role as CheckedRole]);
	const health = $derived.by((): Health | 'checking' | undefined => {
		if (!savedModel) return { tone: 'quiet', text: 'No model picked' };
		if (embed) return index;
		if (checked === 'checking' || !checked) return checked;
		if (checked.ok) return { tone: 'good', text: 'Working' };
		return { tone: 'bad', text: shared ? 'Not working' : `Not working: ${checked.reason}` };
	});
	// The provider to fix when its key was rejected or its cap is spent.
	const editable = $derived(
		!shared && !settings.fixed && onedit && typeof checked === 'object' && fixInProvider(checked)
			? settings.provider(checked.providerId)
			: undefined
	);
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
			savedProviderId = providerId;
		}
	}

	function use(p: { id: string }, picked: string) {
		providerId = p.id;
		model = picked;
		failure = '';
		void save(picked);
	}

	const check = () => settings.check(role.role as CheckedRole);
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
					{#if editable}
						<Button size="sm" variant="outline" onclick={() => onedit?.(editable)}>
							Edit provider
						</Button>
					{/if}
				</div>
			{/if}
			<p class="text-sm text-muted-fg @xl:col-span-2 @3xl:col-span-1">{job.what}</p>
		</div>
		<Field label="Provider">
			<Select
				value={providerId}
				onchange={(e) => pickProvider(e.currentTarget.value)}
				required
				disabled={settings.fixed}
			>
				<option value="" disabled>Pick a provider</option>
				{#each providers as p (p.id)}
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
					? builtinHint
					: cloud[providerId]
						? `Suggested: ${cloud[providerId]}.`
						: `Suggested: ${suggestedEmbedModel} (ollama pull ${suggestedEmbedModel}).`}
			suggestion={cloud[providerId]}
			disabled={settings.fixed}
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
	{#if suggested}
		<section
			aria-label="Suggested model"
			class="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-md border border-dashed p-4 text-sm @3xl:ml-[calc(14rem+1.5rem)]"
		>
			<p class="max-w-prose">
				Suggested: <span class="font-medium">{suggested.model}</span> on {suggested.provider.name}.
				{#if suggested.provider.type === 'ollama'}
					<span class="text-muted-fg">Run ollama pull {suggested.model} on that server first.</span>
				{/if}
			</p>
			<Button
				size="sm"
				variant="outline"
				onclick={() => use(suggested!.provider, suggested!.model)}
			>
				Use {suggested.model}
			</Button>
		</section>
	{/if}
	{#if offer}
		<section
			aria-label="Suggested cloud model"
			class="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-md border border-dashed p-4 text-sm @3xl:ml-[calc(14rem+1.5rem)]"
		>
			<div class="flex max-w-prose flex-col gap-1">
				<p class="font-medium">Sharper search: {offer.model} on {offer.provider.name}</p>
				<p class="text-muted-fg">
					Embedding {films > 0 ? `your ${films.toLocaleString('en-US')}` : '10,000'} films costs
					{cloudEmbedCost(films > 0 ? films : 10_000)}, once. Your films' titles, cast and summaries
					are sent to {offer.provider.name}; later syncs send only the films that changed.
				</p>
			</div>
			<Button size="sm" variant="outline" onclick={() => use(offer.provider, offer.model)}>
				Use {offer.model}
			</Button>
		</section>
	{/if}
</form>
