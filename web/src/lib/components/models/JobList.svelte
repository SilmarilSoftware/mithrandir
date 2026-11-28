<script lang="ts">
	import JobCard from './JobCard.svelte';
	import type { Health, ModelSettings } from './settings.svelte';

	// Every job's model picks, one full-width row each, in one panel. Setup and
	// Settings › AI models both use it, so the layout changes here once.
	let { settings, index, films }: { settings: ModelSettings; index?: Health; films?: number } =
		$props();
</script>

<div class="flex flex-col divide-y rounded-lg border bg-surface">
	{#each settings.roles as role (role.role)}
		<JobCard {settings} {role} {index} {films} />
	{/each}
</div>
