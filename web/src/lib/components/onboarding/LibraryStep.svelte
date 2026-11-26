<script lang="ts">
	import type { SetupFlow } from '$lib/onboarding/flow.svelte';
	import LibrarySwitches from '../library/LibrarySwitches.svelte';
	import ErrorState from '../shell/ErrorState.svelte';

	let { flow }: { flow: SetupFlow } = $props();

	let retryFailure = $state('');
	async function retry() {
		retryFailure = await flow.retrySync();
	}

	const failure = $derived(retryFailure || flow.syncFailure);
</script>

<!-- Setup's step 2: the admin turns on the libraries Mithrandir organises. -->
<p class="text-sm">
	Mithrandir syncs, indexes and auto-categorizes only the libraries you turn on. It only reads;
	nothing changes in Plex. You can change this later in Settings › Libraries.
</p>

{#if !flow.done('server')}
	<p class="text-sm text-muted-fg">Connect a server first, and its movie libraries show here.</p>
{:else if flow.libraries.length > 0}
	<LibrarySwitches libraries={flow.libraries} onchange={(id, on) => flow.setEnabled(id, on)} />
{:else if failure}
	<ErrorState message={failure} onretry={retry} />
{:else if flow.syncs.length > 0}
	<p role="status" class="text-sm text-muted-fg">Looking for movie libraries on your server…</p>
{:else}
	<p class="text-sm text-muted-fg">
		Your server has no movie libraries. Mithrandir works with movie libraries for now; add one in
		Plex, or connect another server.
	</p>
{/if}
