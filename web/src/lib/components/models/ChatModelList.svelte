<script lang="ts">
	import Badge from '#lib/components/ui/Badge.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Dialog from '#lib/components/ui/Dialog.svelte';
	import Field from '#lib/components/ui/Field.svelte';
	import Input from '#lib/components/ui/Input.svelte';
	import Dropdown from '#lib/components/ui/Dropdown.svelte';
	import ModelPicker from './ModelPicker.svelte';
	import {
		jobs,
		servesRole,
		type ChatModel,
		type Health,
		type ModelSettings
	} from './settings.svelte';

	// The Chat job on the Settings page: the models people can pick when they
	// chat, each with the name and note they see, and the default new chats
	// start on. Adding a model first checks that it can call chat's tools.
	let { settings }: { settings: ModelSettings } = $props();

	const models = $derived(settings.chatModels ?? []);
	const dot = { good: 'bg-success', bad: 'bg-danger', quiet: 'bg-muted-fg' };

	// Each model's health from its last check, and the job's from all of them.
	function healthOf(m: ChatModel): Health | 'checking' {
		const c = settings.chatChecks[m.id];
		if (c === 'checking') return 'checking';
		if (!c) return { tone: 'quiet', text: 'Not checked yet' };
		return c.ok ? { tone: 'good', text: 'Working' } : { tone: 'bad', text: 'Not working' };
	}
	const summary = $derived.by((): Health | 'checking' => {
		if (models.length === 0) return { tone: 'quiet', text: 'No model offered' };
		const checks = models.map((m) => settings.chatChecks[m.id]);
		if (checks.includes('checking')) return 'checking';
		const done = checks.filter((c) => typeof c === 'object');
		if (done.length === 0) return { tone: 'quiet', text: 'Not checked yet' };
		const working = done.filter((c) => c.ok).length;
		if (models.length === 1) return healthOf(models[0]) as Health;
		return {
			tone: working < done.length ? 'bad' : done.length === models.length ? 'good' : 'quiet',
			text: `${working} of ${models.length} working`
		};
	});

	// The row being edited, and its fields.
	let editing = $state('');
	let editName = $state('');
	let editNote = $state('');
	let rowFailure = $state('');
	function edit(m: ChatModel) {
		editing = m.id;
		editName = m.name;
		editNote = m.note;
		rowFailure = '';
	}
	async function saveEdit(m: ChatModel) {
		rowFailure = await settings.updateChatModel(m.id, editName.trim(), editNote.trim());
		if (!rowFailure) editing = '';
	}
	// Removing asks once, naming the model and what stays.
	let removing = $state<ChatModel | null>(null);
	let confirming = $state(false);
	const defaultName = $derived(models.find((m) => m.default)?.name ?? 'the default');
	async function remove() {
		const m = removing;
		confirming = false;
		if (!m) return;
		rowFailure = await settings.removeChatModel(m.id);
		if (!rowFailure) editing = '';
	}
	async function makeDefault(m: ChatModel) {
		rowFailure = await settings.makeChatModelDefault(m.id);
	}

	// The Add a model form.
	let adding = $state(false);
	let providerId = $state('');
	let model = $state('');
	let name = $state('');
	let note = $state('');
	let named = $state(false); // the admin typed a name, so a new pick keeps it
	let addStatus = $state<'' | 'checking'>('');
	let addFailure = $state('');
	const chatProviders = $derived(settings.providers.filter((p) => servesRole(p, 'chat')));
	function openAdd() {
		adding = true;
		providerId = chatProviders.length === 1 ? chatProviders[0].id : '';
		model = name = note = addFailure = '';
		named = false;
	}
	function pickProvider(id: string) {
		providerId = id;
		model = '';
		if (!named) name = '';
	}
	function pickModel(m: string) {
		model = m;
		if (!named) name = m;
	}
	async function add(e: SubmitEvent) {
		e.preventDefault();
		if (!providerId || !model || !name.trim()) return;
		addStatus = 'checking';
		addFailure = await settings.addChatModel({
			providerId,
			model,
			name: name.trim(),
			note: note.trim()
		});
		addStatus = '';
		if (!addFailure) adding = false;
	}

	const providerName = (id: string) => settings.provider(id)?.name ?? 'a removed provider';
	// The note as people see it, quoted, before the model it describes.
	const quoted = (note: string) => (note ? `“${note}” · ` : '');
</script>

{#snippet healthLine(h: Health | 'checking', label: string)}
	<span role="status" aria-label={label} class="flex items-center gap-2 text-sm">
		{#if h === 'checking'}
			<span aria-hidden="true" class="size-2 rounded-full bg-muted-fg"></span>Checking…
		{:else}
			<span aria-hidden="true" class="size-2 shrink-0 rounded-full {dot[h.tone]}"></span>{h.text}
		{/if}
	</span>
{/snippet}

<section aria-label="Chat job" class="@container p-5">
	<div class="grid gap-x-6 gap-y-4 @3xl:grid-cols-[14rem_1fr]">
		<div class="flex flex-col gap-1">
			<h4 class="text-lg font-semibold">{jobs.chat.label}</h4>
			<div class="flex min-h-8 flex-wrap items-center gap-3">
				{@render healthLine(summary, 'Chat health')}
				{#if models.length > 0 && summary !== 'checking'}
					<Button size="sm" variant="outline" onclick={() => settings.checkChatModels()}>
						{models.length === 1 ? 'Check' : 'Check all'}
					</Button>
				{/if}
			</div>
			<p class="text-sm text-muted-fg">
				{jobs.chat.what} People pick one of these when they chat; new chats start on the default.
			</p>
		</div>
		<div class="flex min-w-0 flex-col gap-3">
			{#if models.length > 0}
				<ul aria-label="Chat models" class="divide-y rounded-md border">
					{#each models as m (m.id)}
						<li aria-label={m.name} class="flex flex-col gap-3 px-4 py-3">
							{#if editing === m.id}
								<form
									aria-label="Edit {m.name}"
									class="@container/edit flex flex-col gap-3"
									onsubmit={(e) => (e.preventDefault(), saveEdit(m))}
								>
									<div class="grid gap-x-4 gap-y-3 @xl/edit:grid-cols-2">
										<Field label="Name people see">
											<Input bind:value={editName} required maxlength={60} />
										</Field>
										<Field label="Note people see" hint="Optional. A few words on when to pick it.">
											<Input bind:value={editNote} maxlength={120} />
										</Field>
									</div>
									<div class="flex flex-wrap items-center justify-end gap-2">
										<span class="mr-auto text-xs text-muted-fg">
											<span class="font-mono">{m.model}</span> on {providerName(m.providerId)}
										</span>
										{#if !m.default}
											<Button
												size="sm"
												variant="ghost"
												onclick={() => ([removing, confirming] = [m, true])}
											>
												Remove
											</Button>
										{/if}
										<Button size="sm" variant="ghost" onclick={() => (editing = '')}>Cancel</Button>
										<Button size="sm" type="submit">Save</Button>
									</div>
								</form>
							{:else}
								<div class="flex flex-wrap items-center gap-x-4 gap-y-2">
									<div class="flex min-w-0 flex-1 basis-60 flex-col gap-0.5">
										<span class="flex flex-wrap items-center gap-2 font-medium">
											{m.name}
											{#if m.default}<Badge tone="accent">Default</Badge>{/if}
											<Badge>{m.local ? 'Local' : 'Cloud'}</Badge>
										</span>
										<span class="truncate text-xs text-muted-fg">
											{quoted(m.note)}<span class="font-mono">{m.model}</span> on
											{providerName(m.providerId)}
										</span>
									</div>
									{@render healthLine(healthOf(m), `${m.name} health`)}
									{#if !settings.fixed}
										<div class="flex items-center gap-2">
											{#if !m.default}
												<Button size="sm" variant="outline" onclick={() => makeDefault(m)}>
													Make default
												</Button>
											{/if}
											<Button size="sm" variant="ghost" onclick={() => edit(m)}>Edit</Button>
										</div>
									{/if}
								</div>
								{const c = $derived(settings.chatChecks[m.id])}
								{#if typeof c === 'object' && !c.ok}
									<p class="text-sm text-danger">{c.reason}</p>
								{/if}
							{/if}
						</li>
					{/each}
				</ul>
			{/if}
			{#if rowFailure}<p role="alert" class="text-sm text-danger">{rowFailure}</p>{/if}
			{#if adding}
				<form
					aria-label="Add a chat model"
					class="flex flex-col gap-4 rounded-md border border-dashed p-4"
					onsubmit={add}
				>
					<p class="text-sm font-medium">Add a model people can pick</p>
					<div class="grid gap-x-4 gap-y-3 @xl:grid-cols-2">
						<Field label="Provider">
							<Dropdown
								label="Provider"
								value={providerId}
								placeholder="Pick a provider"
								options={chatProviders.map((p) => ({ value: p.id, label: p.name }))}
								onpick={pickProvider}
							/>
						</Field>
						<ModelPicker {settings} {providerId} bind:value={model} onpick={pickModel} />
						<Field label="Name people see">
							<Input
								bind:value={name}
								required
								maxlength={60}
								oninput={() => (named = name.trim() !== '')}
							/>
						</Field>
						<Field label="Note people see" hint="Optional. A few words on when to pick it.">
							<Input bind:value={note} maxlength={120} />
						</Field>
					</div>
					<div class="flex flex-wrap items-center justify-end gap-2">
						<span aria-live="polite" class="mr-auto text-xs">
							{#if addFailure}
								<span role="alert" class="text-danger">{addFailure}</span>
							{:else if addStatus === 'checking'}
								<span class="text-muted-fg">Checking that it can use chat's tools…</span>
							{:else}
								<span class="text-muted-fg">Adding it checks that it can use chat's tools.</span>
							{/if}
						</span>
						<Button size="sm" variant="ghost" onclick={() => (adding = false)}>Cancel</Button>
						<Button
							size="sm"
							type="submit"
							disabled={!providerId || !model || !name.trim() || addStatus === 'checking'}
						>
							Add and check
						</Button>
					</div>
				</form>
			{:else if !settings.fixed}
				<div>
					<Button
						size="sm"
						variant="outline"
						onclick={openAdd}
						disabled={chatProviders.length === 0}
					>
						Add a model
					</Button>
				</div>
				{#if chatProviders.length === 0}
					<p class="text-sm text-muted-fg">Add a provider below first.</p>
				{/if}
			{/if}
		</div>
	</div>
</section>

<Dialog
	bind:open={confirming}
	title="Remove {removing?.name ?? ''} from chat?"
	description="People can no longer pick it, and anyone who did goes back to {defaultName}. {removing
		? providerName(removing.providerId)
		: ''} and its other models stay, and past chats keep their replies."
>
	{#snippet footer()}
		<Button variant="outline" onclick={() => (confirming = false)}>Cancel</Button>
		<Button variant="danger" onclick={remove}>Remove</Button>
	{/snippet}
</Dialog>
