<script lang="ts">
	import type { components } from '$lib/api/schema';
	import Progress from '../ui/Progress.svelte';

	let { job }: { job: components['schemas']['Job'] } = $props();
</script>

<!-- One library sync in flight, kept current by the caller from the event stream. -->
<div
	role="status"
	class="flex flex-col gap-2 rounded-lg border bg-accent p-4 text-sm text-accent-fg"
>
	{#if job.status === 'queued'}
		<span>A library sync is waiting to start.</span>
	{:else if job.progressTotal > 0}
		<span>Syncing: {job.progressDone} of {job.progressTotal} movies</span>
		<Progress label="Sync progress" value={job.progressDone} max={job.progressTotal} />
	{:else}
		<span>Syncing…</span>
	{/if}
</div>
