<script lang="ts">
	import Badge from '../ui/Badge.svelte';
	import { stateLabel, stateTone, type ProposalState } from '$lib/proposals/states';

	let { state }: { state: ProposalState } = $props();
</script>

<Badge tone={stateTone[state]}>{stateLabel[state]}</Badge>
