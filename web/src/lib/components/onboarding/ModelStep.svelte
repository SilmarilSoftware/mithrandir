<script lang="ts">
	import { resolve } from '$app/paths';
	import ProviderForm from '../models/ProviderForm.svelte';
	import JobList from '../models/JobList.svelte';
	import {
		checkedRoles,
		isBuiltin,
		suggestedEmbedModel,
		typeLabel,
		type ModelSettings
	} from '../models/settings.svelte';
	import Badge from '../ui/Badge.svelte';
	import Button from '../ui/Button.svelte';
	import Dialog from '../ui/Dialog.svelte';

	let { settings }: { settings: ModelSettings } = $props();

	let adding = $state(false);
	// The built-in embedder is there from the start, but chat needs a host.
	const hosts = $derived(settings.providers.filter((p) => !isBuiltin(p)));
	// Done means working: once a job has a provider and a model, its check
	// runs by itself, here only, so the step is not done while a model fails.
	// The demo's bundled model is fixed and known to work.
	$effect(() => {
		if (settings.fixed) return;
		for (const role of checkedRoles) {
			const r = settings.roles.find((x) => x.role === role);
			if (r?.providerId && r.model && !settings.checks[role]) void settings.check(role);
		}
	});
	const builtinEmbed = $derived(
		isBuiltin(settings.provider(settings.roles.find((r) => r.role === 'embed')?.providerId ?? null))
	);
</script>

<p class="text-sm">
	A language model suggests collections and answers when you chat about your library. A local server
	such as Ollama keeps everything on your network. A cloud provider (Anthropic, Google, OpenAI,
	OpenRouter) receives your movie titles, summaries and chat text.
</p>

<div class="flex flex-col gap-2">
	<h4 class="text-sm font-medium">1. Add where your models run</h4>
	{#if settings.providers.length > 0}
		<ul aria-label="Providers" class="flex flex-wrap gap-2">
			{#each settings.providers as p (p.id)}
				<li class="flex items-center gap-2 rounded-md border px-3 py-1.5 text-sm">
					{p.name}
					<Badge>{typeLabel(p.type)}</Badge>
				</li>
			{/each}
		</ul>
	{/if}
	{#if settings.fixed}
		<p class="text-sm text-muted-fg">This is a demo: it uses the bundled demo model.</p>
	{:else}
		<div>
			<Button
				variant={hosts.length > 0 ? 'outline' : 'primary'}
				size="sm"
				onclick={() => (adding = true)}
			>
				{hosts.length > 0 ? 'Add another provider' : 'Add a provider'}
			</Button>
		</div>
	{/if}
</div>

{#if settings.providers.length > 0}
	<div class="flex flex-col gap-3">
		<h4 class="text-sm font-medium">2. Pick a model for each job</h4>
		<p class="text-sm text-muted-fg">
			{#if builtinEmbed}
				The search index already uses the built-in embedding model, which runs inside Mithrandir.
			{:else}
				The search index needs an embedding model; we suggest {suggestedEmbedModel} on Ollama.
			{/if}
		</p>
		<JobList {settings} />
	</div>
{/if}

<p class="text-sm text-muted-fg">
	Each job's model is checked as soon as it is picked. To change these later, open
	<a href={resolve('/settings/models')} class="underline">Settings › AI models</a>.
</p>

<Dialog bind:open={adding} title="Add provider">
	<ProviderForm {settings} ondone={() => (adding = false)} />
</Dialog>
