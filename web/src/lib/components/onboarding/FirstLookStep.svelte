<script lang="ts">
	import { firstLookLines, type LookState } from '$lib/onboarding/firstlook';
	import type { SetupFlow } from '$lib/onboarding/flow.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import Badge from '../ui/Badge.svelte';
	import Button from '../ui/Button.svelte';

	let { flow }: { flow: SetupFlow } = $props();

	let retryFailure = $state('');
	let categorizeFailure = $state('');
	async function retrySync() {
		retryFailure = await flow.retrySync();
	}
	async function categorize(id: string) {
		categorizeFailure = await flow.categorize(id);
	}

	const admin = $derived(flow.models !== null);
	const on = $derived(flow.home.filter((l) => l.enabled));
	const syncFailure = $derived(retryFailure || flow.syncFailure);
	const tone = {
		waiting: 'neutral',
		working: 'accent',
		done: 'success',
		failed: 'danger'
	} as const;
	const word: Record<LookState, string> = {
		waiting: 'Waiting',
		working: 'Working',
		done: 'Done',
		failed: 'Failed'
	};
</script>

<!-- Setup's last step: follows each library's sync, search index and first auto-categorize run. -->
<p class="text-sm">
	Mithrandir reads each library you turned on, indexes it so chat can search by meaning{admin
		? ', then looks for films that belong together'
		: ''}. A big library takes a while; you can leave this page and come back.
</p>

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
			{#each firstLookLines(lib, admin) as line (line.label)}
				<dt class="text-muted-fg">{line.label}</dt>
				<dd><span role="status" aria-label="{lib.title} {line.label}">{line.text}</span></dd>
				<dd><Badge tone={tone[line.state]}>{word[line.state]}</Badge></dd>
			{/each}
		</dl>
		{#if admin && lib.syncedAt && !(lib.jobs ?? []).length && lib.lastCategorize?.status !== 'succeeded'}
			<div>
				<Button size="sm" variant="secondary" onclick={() => categorize(lib.id)}>
					Auto-categorize now
				</Button>
			</div>
		{/if}
	</section>
{/each}
