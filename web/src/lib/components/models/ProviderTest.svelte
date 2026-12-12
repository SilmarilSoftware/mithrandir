<script lang="ts">
	import Badge from '#lib/components/ui/Badge.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import ModelPicker from './ModelPicker.svelte';
	import type { ModelSettings, Provider, TestResult } from './settings.svelte';

	let { settings, provider }: { settings: ModelSettings; provider: Provider } = $props();

	let model = $state('');
	let result = $state<TestResult | null>(null);
	let failure = $state('');
	let running = $state(false);

	async function run(event: SubmitEvent) {
		event.preventDefault();
		running = true;
		failure = '';
		result = null;
		const outcome = await settings.test(provider.id, model);
		running = false;
		if (typeof outcome === 'string') failure = outcome;
		else result = outcome;
	}
</script>

<form class="flex flex-col gap-3" onsubmit={run}>
	<ModelPicker
		{settings}
		providerId={provider.id}
		bind:value={model}
		hint="A tiny tool call and a JSON schema call, sent to this model."
	/>
	<div><Button type="submit" disabled={running}>{running ? 'Testing…' : 'Run test'}</Button></div>
</form>
{#if failure}<p role="alert" class="text-sm text-danger">{failure}</p>{/if}
{#if result}
	<ul aria-label="Test results" class="flex flex-col gap-2 text-sm">
		{#each [{ label: 'Tool call', check: result.tools }, { label: 'Structured output', check: result.structuredOutput }] as row (row.label)}
			<li aria-label={row.label} class="flex flex-wrap items-center gap-2">
				<span class="font-medium">{row.label}</span>
				<Badge tone={row.check.ok ? 'success' : 'danger'}>
					{row.check.ok ? 'Passed' : 'Failed'}
				</Badge>
				{#if row.check.error}<span class="text-muted-fg">{row.check.error}</span>{/if}
			</li>
		{/each}
	</ul>
{/if}
