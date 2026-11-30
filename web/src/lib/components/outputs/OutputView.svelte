<script lang="ts">
	import { goto, invalidateAll } from '$app/navigation';
	import { resolve } from '$app/paths';
	import type { OutputDetail } from '$lib/outputs/drift';
	import OutputDrift from './OutputDrift.svelte';
	import OutputFilms from './OutputFilms.svelte';
	import OutputHero from './OutputHero.svelte';

	// One managed collection or playlist: the hero with its actions, what
	// Plex changed when it no longer matches, then its films.
	let {
		output,
		now = () => new Date(),
		onsaved = () => invalidateAll(),
		ondeleted = () => goto(resolve('/collections'))
	}: {
		output: OutputDetail;
		now?: () => Date;
		onsaved?: () => Promise<void> | void;
		ondeleted?: () => Promise<void> | void;
	} = $props();

	const drifted = $derived(output.drift.status === 'drifted' || output.drift.status === 'missing');
</script>

<div class="flex flex-col gap-8">
	<OutputHero {output} {now} {onsaved} {ondeleted} />
	{#if drifted}
		<OutputDrift {output} {now} />
	{/if}
	<OutputFilms {output} {onsaved} />
</div>
