<script lang="ts">
	import type { SetupFlow } from '#lib/onboarding/flow.svelte.ts';
	import LibrarySwitches from '../library/LibrarySwitches.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';
	import Switch from '../ui/Switch.svelte';
	import { toast } from '../ui/toast.svelte';

	let { flow, oncontinue }: { flow: SetupFlow; oncontinue: () => void } = $props();

	let retryFailure = $state('');
	async function retry() {
		retryFailure = await flow.retrySync();
	}

	const failure = $derived(retryFailure || flow.syncFailure);

	// Until the admin confirms, the switches only pick: nothing is turned on
	// or read until Continue, which then opens the next step.
	let picked = $state<string[]>([]);
	let saving = $state(false);
	let saveFailure = $state('');
	const confirmed = $derived(flow.done('libraries'));
	const label = $derived(
		`Continue with ${picked.length} ${picked.length === 1 ? 'library' : 'libraries'}`
	);

	const pick = (id: string, on: boolean) =>
		(picked = on ? [...picked, id] : picked.filter((p) => p !== id));

	async function confirm() {
		saving = true;
		saveFailure = '';
		for (const id of picked) {
			saveFailure = await flow.setEnabled(id, true);
			if (!saveFailure) continue;
			// A library turned on before this one already completes the step,
			// which swaps to the plain switches and hides the inline error.
			if (flow.done('libraries')) {
				const title = flow.libraries.find((l) => l.id === id)?.title ?? 'A library';
				toast(`${title} stayed off. ${saveFailure}`, 'danger');
			}
			break;
		}
		saving = false;
		if (!saveFailure) oncontinue();
	}
</script>

<!-- Setup's step 2: the admin picks the libraries Mithrandir organises. -->
<p class="text-sm">
	Mithrandir syncs, indexes and auto-categorizes only the libraries you turn on. It only reads;
	nothing changes in Plex. You can change this later in Settings › Libraries.
</p>

{#if !flow.done('server')}
	<p class="text-sm text-muted-fg">
		Connect a server first, and its movie and TV libraries show here.
	</p>
{:else if flow.libraries.length > 0 && confirmed}
	<LibrarySwitches libraries={flow.libraries} onchange={(id, on) => flow.setEnabled(id, on)} />
{:else if flow.libraries.length > 0}
	<List label="Libraries">
		{#each flow.libraries as lib (lib.id)}
			<ListItem label={lib.title}>
				<span class="truncate font-medium">{lib.title}</span>
				<span class="text-sm text-muted-fg">{lib.serverName}</span>
				{#snippet actions()}
					<Switch
						label="Organise {lib.title}"
						checked={picked.includes(lib.id)}
						disabled={saving}
						onchange={(on) => pick(lib.id, on)}
					/>
				{/snippet}
			</ListItem>
		{/each}
	</List>
	{#if saveFailure}
		<p role="alert" class="text-sm text-danger">{saveFailure}</p>
	{/if}
	<div class="flex flex-wrap items-center gap-3">
		<Button disabled={picked.length === 0 || saving} onclick={confirm}>{label}</Button>
		{#if picked.length === 0}
			<p class="text-sm text-muted-fg">Turn on at least one library to continue.</p>
		{/if}
	</div>
{:else if failure}
	<ErrorState message={failure} onretry={retry} />
{:else if flow.syncs.length > 0}
	<p role="status" class="text-sm text-muted-fg">
		Looking for movie and TV libraries on your server…
	</p>
{:else}
	<p class="text-sm text-muted-fg">
		Your server has no movie or TV libraries. Mithrandir works with those for now; add one in Plex,
		or connect another server.
	</p>
{/if}
