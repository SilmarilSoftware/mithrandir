<script lang="ts">
	import type { components } from '$lib/api/schema';
	import { SetupFlow } from '$lib/onboarding/flow.svelte';
	import { firstUndone, hasNext, openAfter, type SetupPress } from '$lib/onboarding/steps';
	import Button from '../ui/Button.svelte';
	import Progress from '../ui/Progress.svelte';
	import FirstLookStep from './FirstLookStep.svelte';
	import LibraryStep from './LibraryStep.svelte';
	import ModelStep from './ModelStep.svelte';
	import NextSteps from './NextSteps.svelte';
	import ServerStep from './ServerStep.svelte';
	import SetupStep from './SetupStep.svelte';

	let { flow }: { flow: SetupFlow } = $props();

	// The open step: the first not done when the page opens, then only what the
	// user presses. A step getting done never moves on by itself.
	// svelte-ignore state_referenced_locally
	let open = $state(firstUndone(flow.steps));
	const press = (p: SetupPress) => (open = openAfter(flow.steps, open, p));
	const doneCount = $derived(flow.steps.filter((s) => s.done).length);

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
				ontoggle={() => press({ toggle: step.id })}
			>
				{#if step.id === 'server'}
					<ServerStep {flow} />
				{:else if step.id === 'libraries'}
					<LibraryStep {flow} oncontinue={() => press({ continue: 'libraries' })} />
				{:else if step.id === 'models' && flow.models}
					<ModelStep settings={flow.models} />
				{:else if step.id === 'first-look'}
					<FirstLookStep {flow} />
				{/if}
				<!-- The library step confirms its picks with its own Continue until one is on. -->
				{#if hasNext(flow.steps, step.id) && (step.id !== 'libraries' || step.done)}
					<div class="flex flex-wrap items-center gap-3">
						<Button disabled={!step.done} onclick={() => press({ continue: step.id })}>
							Continue
						</Button>
						{#if step.blocker}
							<p class="text-sm text-muted-fg">{step.blocker}</p>
						{/if}
					</div>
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
