<script lang="ts">
	import Badge from '#lib/components/ui/Badge.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import Dialog from '#lib/components/ui/Dialog.svelte';
	import List from '#lib/components/ui/List.svelte';
	import ListItem from '#lib/components/ui/ListItem.svelte';
	import { toast } from '#lib/components/ui/toast.svelte.ts';
	import EmptyState from '#lib/components/shell/EmptyState.svelte';
	import ProviderForm from './ProviderForm.svelte';
	import ProviderTest from './ProviderTest.svelte';
	import JobList from './JobList.svelte';
	import {
		ModelSettings,
		indexHealth,
		isBuiltin,
		typeLabel,
		type ChatModel,
		type IndexSummary,
		type Provider,
		type Role
	} from './settings.svelte';

	// indexes: each library's search index, for the Search index card.
	// films: how many films the enabled libraries hold.
	// fixed: a demo instance, whose settings are shown read-only.
	// chatModels: the chat models people can pick; without them Chat picks
	// one model like the other jobs.
	let {
		providers,
		roles,
		chatModels,
		indexes = [],
		films = 0,
		fixed = false
	}: {
		providers: Provider[];
		roles: Role[];
		chatModels?: ChatModel[];
		indexes?: IndexSummary[];
		films?: number;
		fixed?: boolean;
	} = $props();

	// svelte-ignore state_referenced_locally
	const settings = new ModelSettings(providers, roles, fixed, chatModels);

	// The dialogs: the provider form (new, or editing `editTarget`) and the test.
	let formOpen = $state(false);
	let editTarget = $state<Provider | undefined>();
	let testOpen = $state(false);
	let testTarget = $state<Provider | undefined>();

	const openForm = (p?: Provider) => ((editTarget = p), (formOpen = true));
	const openTest = (p: Provider) => ((testTarget = p), (testOpen = true));
	let confirmDelete = $state('');

	async function remove(p: Provider) {
		confirmDelete = '';
		const failure = await settings.remove(p.id);
		toast(failure || `Deleted ${p.name}.`, failure ? 'danger' : 'success');
	}
</script>

<div class="flex flex-col gap-8">
	<section aria-labelledby="jobs-heading" class="flex flex-col gap-3">
		<div class="flex flex-col gap-1">
			<h3 id="jobs-heading" class="text-xl font-semibold">What each job uses</h3>
			<p class="text-sm text-muted-fg">
				{settings.fixed
					? 'This is a demo: its model settings are fixed to the bundled demo model.'
					: 'Changes save as you pick.'}
			</p>
		</div>
		<JobList {settings} index={indexHealth(indexes)} {films} />
	</section>

	<section aria-labelledby="providers-heading" class="flex flex-col gap-3">
		<div class="flex flex-wrap items-end justify-between gap-3">
			<div class="flex flex-col gap-1">
				<h3 id="providers-heading" class="text-xl font-semibold">Providers</h3>
				<p role="note" class="max-w-prose text-sm text-muted-fg">
					A cloud provider (Anthropic, Google, OpenAI, OpenRouter or any other hosted service)
					receives your movie titles, summaries and chat text. A local server such as Ollama keeps
					them on your network.
				</p>
			</div>
			{#if !settings.fixed}<Button onclick={() => openForm()}>Add provider</Button>{/if}
		</div>
		{#if settings.providers.length === 0}
			<EmptyState title="No providers yet">Add a local or cloud model provider.</EmptyState>
		{:else}
			<List label="Providers">
				{#each settings.providers as p (p.id)}
					<ListItem label={p.name}>
						<span class="flex flex-wrap items-center gap-2 font-medium">
							{p.name}
							<Badge>{typeLabel(p.type)}</Badge>
							{#if p.apiKeySet}<Badge tone="accent">Key stored</Badge>{/if}
						</span>
						{#if p.baseUrl}<span class="truncate font-mono text-xs text-muted-fg">
								{p.baseUrl}
							</span>{/if}
						{#if isBuiltin(p)}<span class="text-xs text-muted-fg">
								Runs inside Mithrandir, for the search index only. Nothing to test or edit.
							</span>{/if}
						{#snippet actions()}
							{#if !isBuiltin(p)}
								<Button size="sm" variant="outline" onclick={() => openTest(p)}>Test</Button>
							{/if}
							{#if !isBuiltin(p) && !settings.fixed}
								<Button size="sm" variant="outline" onclick={() => openForm(p)}>Edit</Button>
								{#if confirmDelete === p.id}
									<Button size="sm" variant="danger" onclick={() => remove(p)}>
										Delete for good
									</Button>
								{:else}
									<Button size="sm" variant="ghost" onclick={() => (confirmDelete = p.id)}>
										Delete
									</Button>
								{/if}
							{/if}
						{/snippet}
					</ListItem>
				{/each}
			</List>
		{/if}
	</section>
</div>

<Dialog bind:open={formOpen} title={editTarget ? `Edit ${editTarget.name}` : 'Add provider'}>
	<ProviderForm {settings} provider={editTarget} ondone={() => (formOpen = false)} />
</Dialog>
<Dialog bind:open={testOpen} title="Test {testTarget?.name ?? ''}">
	{#if testTarget}<ProviderTest {settings} provider={testTarget} />{/if}
</Dialog>
