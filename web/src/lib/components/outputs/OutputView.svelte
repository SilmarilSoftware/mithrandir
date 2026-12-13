<script lang="ts">
	import { goto, refreshAll } from '$app/navigation';
	import { resolve } from '$app/paths';
	import type { OutputDetail } from '#lib/outputs/drift.ts';
	import OutputDrift from './OutputDrift.svelte';
	import OutputFilms from './OutputFilms.svelte';
	import OutputHero from './OutputHero.svelte';

	// One managed collection or playlist: the hero with its actions, what
	// Plex changed when it no longer matches, then its films.
	let {
		output,
		now = () => new Date(),
		onsaved = () => refreshAll(),
		ondeleted = () => goto(resolve('collections'))
	}: {
		output: OutputDetail;
		now?: () => Date;
		onsaved?: () => Promise<void> | void;
		ondeleted?: () => Promise<void> | void;
	} = $props();

	let hero: OutputHero;
	const drifted = $derived(output.drift.status === 'drifted' || output.drift.status === 'missing');
</script>

<div class="flex flex-col gap-8">
	<OutputHero bind:this={hero} {output} {now} {onsaved} {ondeleted} />
	{#if drifted}
		<OutputDrift {output} {now} onsync={(direction) => hero.sync(direction)} />
	{/if}
	<OutputFilms {output} {onsaved} />
</div>
