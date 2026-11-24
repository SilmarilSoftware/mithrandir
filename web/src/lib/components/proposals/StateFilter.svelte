<script lang="ts">
	import { stateLabel, states, type ProposalState } from '$lib/proposals/states';

	let {
		counts,
		selected = $bindable()
	}: { counts: Record<ProposalState, number>; selected: ProposalState } = $props();

	// The review states always show; the apply states only when something is in them.
	const shown = $derived(
		states.filter((s) => ['staged', 'approved', 'rejected'].includes(s) || counts[s] > 0)
	);
</script>

<div role="group" aria-label="Filter by state" class="flex flex-wrap gap-1 border-b pb-2">
	{#each shown as s (s)}
		<button
			type="button"
			aria-pressed={selected === s}
			class="rounded-md px-3 py-1.5 text-sm text-muted-fg hover:bg-muted hover:text-fg aria-pressed:bg-accent aria-pressed:font-medium aria-pressed:text-accent-fg"
			onclick={() => (selected = s)}
		>
			{stateLabel[s]} <span class="tabular-nums">{counts[s]}</span>
		</button>
	{/each}
</div>
