<script lang="ts">
	import type { components } from '$lib/api/schema';
	import { SetupFlow } from '$lib/onboarding/flow.svelte';
	import { firstUndone, type StepId } from '$lib/onboarding/steps';
	import Progress from '../ui/Progress.svelte';
	import FirstLookStep from './FirstLookStep.svelte';
	import LibraryStep from './LibraryStep.svelte';
	import ModelStep from './ModelStep.svelte';
	import NextSteps from './NextSteps.svelte';
	import ServerStep from './ServerStep.svelte';
	import SetupStep from './SetupStep.svelte';

	let { flow }: { flow: SetupFlow } = $props();

	// The open step: the one the user picked, else the first not done. When a
	// step gets done, the pick is dropped so the next step opens by itself.
	let picked = $state<StepId | null | undefined>();
	const open = $derived(picked === undefined ? firstUndone(flow.steps) : picked);
	const doneCount = $derived(flow.steps.filter((s) => s.done).length);
	let lastDone = 0;
	$effect(() => {
		if (doneCount > lastDone) picked = undefined;
		lastDone = doneCount;
	});

	const toggle = (id: StepId) => (picked = open === id ? null : id);

	const titles = (libs: components['schemas']['Library'][]) =>
		libs.length === 1 ? libs[0].title : `${libs.length} libraries`;

	const on = $derived(flow.libraries.filter((l) => l.enabled));
	const summaries = $derived({
		server: connectedSummary(flow.servers),
		libraries: on.length ? `Organising ${titles(on)}.` : '',
		models: flow.done('models') ? 'Every job has a model.' : '',
		'first-look': movieSummary(on)
	});
	// The way onward shows as soon as some movies are in.
	const moviesIn = $derived(on.some((l) => l.syncedAt !== null));

	function connectedSummary(servers: components['schemas']['Server'][]) {
		const names = servers.filter((s) => s.connectionId !== null).map((s) => s.name);
		return names.length ? `Connected to ${names.join(', ')}.` : '';
	}

	function movieSummary(libs: components['schemas']['Library'][]) {
		const movies = libs.reduce((n, l) => n + l.itemCount, 0);
		return libs.length ? `${movies} movies in ${titles(libs)}.` : '';
	}

	// Syncs, indexing and categorize runs report progress on the live stream. The stream keeps no
	// history, so each (re)connect reloads.
	$effect(() => {
		const stream = new EventSource('/api/v1/events');
		stream.addEventListener('ready', () => void flow.reload());
		stream.addEventListener('job', (e) => flow.onJob(JSON.parse((e as MessageEvent).data)));
		return () => stream.close();
	});
</script>

<div class="flex max-w-3xl flex-col gap-6">
	<div class="flex flex-col gap-2">
		<p class="text-sm text-muted-fg">{doneCount} of {flow.steps.length} steps done</p>
		<Progress label="Setup progress" value={doneCount} max={flow.steps.length} />
	</div>
	<ol class="flex flex-col gap-3">
		{#each flow.steps as step, i (step.id)}
			<SetupStep
				number={i + 1}
				title={step.title}
				done={step.done}
				open={open === step.id}
				summary={summaries[step.id]}
				ontoggle={() => toggle(step.id)}
			>
				{#if step.id === 'server'}
					<ServerStep {flow} />
				{:else if step.id === 'libraries'}
					<LibraryStep {flow} />
				{:else if step.id === 'models' && flow.models}
					<ModelStep settings={flow.models} />
				{:else if step.id === 'first-look'}
					<FirstLookStep {flow} />
				{/if}
			</SetupStep>
		{/each}
	</ol>
	{#if flow.done('server') && moviesIn}
		<NextSteps
			ready={doneCount === flow.steps.length}
			admin={flow.models !== null}
			modelsDone={flow.models === null || flow.done('models')}
		/>
	{/if}
</div>
