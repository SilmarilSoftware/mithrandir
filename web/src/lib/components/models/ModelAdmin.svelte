<script lang="ts">
	import Badge from '$lib/components/ui/Badge.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Card from '$lib/components/ui/Card.svelte';
	import Dialog from '$lib/components/ui/Dialog.svelte';
	import List from '$lib/components/ui/List.svelte';
	import ListItem from '$lib/components/ui/ListItem.svelte';
	import { toast } from '$lib/components/ui/toast.svelte';
	import EmptyState from '$lib/components/shell/EmptyState.svelte';
	import ProviderForm from './ProviderForm.svelte';
	import ProviderTest from './ProviderTest.svelte';
	import RolePicker from './RolePicker.svelte';
	import { ModelSettings, typeLabel, type Provider, type Role } from './settings.svelte';

	let { providers, roles }: { providers: Provider[]; roles: Role[] } = $props();

	// svelte-ignore state_referenced_locally
	const settings = new ModelSettings(providers, roles);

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

<div class="flex flex-col gap-6">
	<Card title="What a cloud provider sees">
		<p role="note" class="text-sm">
			A cloud provider (Anthropic, Google, OpenAI, OpenRouter or any other hosted service) receives
			your movie titles, summaries and chat text. A local server such as Ollama keeps them on your
			network.
		</p>
	</Card>

	<section class="flex flex-col gap-3">
		<div class="flex items-center justify-between gap-2">
			<h3 class="text-lg font-semibold">Providers</h3>
			<Button onclick={() => openForm()}>Add provider</Button>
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
						{#if p.baseUrl}<span class="truncate text-sm text-muted-fg">{p.baseUrl}</span>{/if}
						{#snippet actions()}
							<Button size="sm" variant="outline" onclick={() => openTest(p)}>Test</Button>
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
						{/snippet}
					</ListItem>
				{/each}
			</List>
		{/if}
	</section>

	<Card
		title="Models per role"
		description="Chat talks with you, Categorize builds proposals in bulk, Embed indexes your library. A pick saves at once."
	>
		<p class="text-sm text-muted-fg">
			Categorize works with models that have a 4k-token context window, and judges better with about
			6k to 8k.
		</p>
		{#each settings.roles as role (role.role)}
			<RolePicker {settings} {role} />
		{/each}
	</Card>
</div>

<Dialog bind:open={formOpen} title={editTarget ? `Edit ${editTarget.name}` : 'Add provider'}>
	<ProviderForm {settings} provider={editTarget} ondone={() => (formOpen = false)} />
</Dialog>
<Dialog bind:open={testOpen} title="Test {testTarget?.name ?? ''}">
	{#if testTarget}<ProviderTest {settings} provider={testTarget} />{/if}
</Dialog>
