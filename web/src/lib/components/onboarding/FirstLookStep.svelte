<script lang="ts">
	import { api } from '$lib/api/client';
	import { costLine, firstLookLines, readyToAsk, type LookState } from '$lib/onboarding/firstlook';
	import type { SetupFlow } from '$lib/onboarding/flow.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import Badge from '../ui/Badge.svelte';
	import Button from '../ui/Button.svelte';

	let { flow }: { flow: SetupFlow } = $props();

	let retryFailure = $state('');
	let categorizeFailure = $state('');
	// The libraries the admin said Not now to, on this visit.
	let skipped = $state<string[]>([]);
	// The cost line of each library setup asks about, by ID.
	let costs = $state<Record<string, string>>({});
	async function retrySync() {
		retryFailure = await flow.retrySync();
	}
	async function categorize(ids: string[]) {
		categorizeFailure = '';
		for (const id of ids) {
			const failure = await flow.categorize(id);
			if (failure) {
				categorizeFailure = failure;
				return;
			}
		}
	}

	const admin = $derived(flow.models !== null);
	const on = $derived(flow.home.filter((l) => l.enabled));
	// Nothing categorizes on its own: once a library is ready, setup asks.
	const asking = $derived(
		admin ? on.filter((l) => readyToAsk(l) && !skipped.includes(l.id)).map((l) => l.id) : []
	);
	const syncFailure = $derived(retryFailure || flow.syncFailure);
	const tone = {
		waiting: 'neutral',
		working: 'accent',
		done: 'success',
		failed: 'danger',
		optional: 'neutral'
	} as const;
	const word: Record<LookState, string> = {
		waiting: 'Waiting',
		working: 'Working',
		done: 'Done',
		failed: 'Failed',
		optional: 'Optional'
	};

	// A paid cloud model's run costs money, so the ask says how much.
	$effect(() => {
		for (const id of asking) {
			if (id in costs) continue;
			costs[id] = '';
			void api
				.GET('/api/v1/libraries/{id}/categorize', { params: { path: { id } } })
				.then(({ data }) => (costs[id] = costLine(data?.estimate)));
		}
	});
</script>

<!-- Setup's last step: follows each library's sync and search index, then asks an admin whether to auto-categorize it. -->
<p class="text-sm">
	Mithrandir reads each library you turned on and indexes it so chat can search by meaning{admin
		? '. Then it can look for films that belong together, if you want it to'
		: ''}. A big library takes a while; you can leave this page and come back.
</p>

{#if asking.length > 1}
	<div>
		<Button onclick={() => categorize(asking)}>Auto-categorize all</Button>
	</div>
{/if}

{#if syncFailure}
	<ErrorState message={syncFailure} onretry={retrySync} />
{/if}
{#if categorizeFailure}
	<ErrorState message={categorizeFailure} />
{/if}

{#if on.length === 0}
	<p class="text-sm text-muted-fg">
		{admin
			? 'Turn on a library above, and its progress shows here.'
			: 'Your movies show here once a server is connected.'}
	</p>
{/if}

{#each on as lib (lib.id)}
	<section aria-label={lib.title} class="flex flex-col gap-3 rounded-lg border bg-raised p-4">
		<h4 class="font-medium">{lib.title}</h4>
		<dl class="grid grid-cols-[auto_1fr_auto] items-center gap-x-4 gap-y-2 text-sm">
			{#each firstLookLines(lib, admin, skipped.includes(lib.id)) as line (line.label)}
				<dt class="text-muted-fg">{line.label}</dt>
				<dd><span role="status" aria-label="{lib.title} {line.label}">{line.text}</span></dd>
				<dd><Badge tone={tone[line.state]}>{word[line.state]}</Badge></dd>
			{/each}
		</dl>
		{#if asking.includes(lib.id)}
			<div class="flex flex-col gap-2">
				<div class="flex flex-wrap gap-2">
					<Button onclick={() => categorize([lib.id])}>Auto-categorize</Button>
					<Button variant="ghost" onclick={() => (skipped = [...skipped, lib.id])}>Not now</Button>
				</div>
				{#if costs[lib.id]}<p class="text-sm text-muted-fg">{costs[lib.id]}</p>{/if}
			</div>
		{/if}
		{#if admin && readyToAsk(lib)}
			<p class="text-sm text-muted-fg">You can do this any time from the library's card on Home.</p>
		{/if}
	</section>
{/each}
