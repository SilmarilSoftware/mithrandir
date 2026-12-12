<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { JobFollower, notConnected, type Job } from '#lib/events.ts';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';
	import { toast } from '../ui/toast.svelte';

	type Space = components['schemas']['DatabaseSpace'];

	// How large the database file is and how much of it is free pages. An
	// upgrade that moved data, or a large delete, leaves free pages that
	// SQLite keeps for later writes; compacting gives them back to the disk.
	// The page follows the database.compact job over the event stream and
	// reads the size again once it succeeds.
	let { space }: { space: Space } = $props();

	let current = $state<Space | null>(null);
	let phase = $state<'idle' | 'starting' | 'running'>('idle');
	let failure = $state('');
	let follower: JobFollower | undefined;

	const shown = $derived(current ?? space);

	$effect(() => () => follower?.stop());

	/** A size in bytes as MB or GB, the units a database here is measured in. */
	function size(bytes: number): string {
		if (bytes >= 1e9) return `${(bytes / 1e9).toFixed(1)} GB`;
		return `${Math.max(bytes / 1e6, bytes > 0 ? 0.1 : 0).toFixed(1)} MB`;
	}

	async function compact() {
		if (phase !== 'idle') return;
		phase = 'starting';
		failure = '';
		follower = new JobFollower(track);
		if (!(await follower.connect())) return end(notConnected);
		const { data, error } = await api.POST('/api/v1/admin/database/compact');
		if (!data) return end(problemDetail(error, 'Could not start compacting the database.'));
		phase = 'running';
		follower.follow(data.job);
	}

	async function track(j: Job) {
		if (j.status === 'failed')
			return end(`The database was not compacted: ${j.error ?? 'it failed'}.`);
		if (j.status !== 'succeeded') return;
		const before = shown.fileBytes;
		const { data } = await api.GET('/api/v1/admin/database');
		if (data) current = data;
		end('');
		toast(
			`Compacted: the database is now ${size(shown.fileBytes)}, down from ${size(before)}.`,
			'success'
		);
	}

	function end(why: string) {
		follower?.stop();
		follower = undefined;
		phase = 'idle';
		failure = why;
	}
</script>

<Card
	title="Database"
	description="Mithrandir keeps the space that deleted data leaves in its database file, to reuse for later writes. Compacting gives it back to the disk."
>
	<p class="text-sm" data-testid="database-space">
		The database is {size(shown.fileBytes)}, of which {size(shown.freeBytes)} is free space.
	</p>
	<p class="text-sm text-muted-fg">
		Compacting rewrites the file, so it needs free disk space about the size of the database.
		Changes wait while it runs, which can take a few minutes on a large library.
	</p>
	{#if phase === 'running'}
		<p class="text-sm" role="status">Compacting the database…</p>
	{/if}
	{#if failure}
		<p role="alert" class="text-sm text-danger">{failure}</p>
	{/if}
	{#snippet footer()}
		<Button
			variant="outline"
			disabled={phase !== 'idle' || shown.freeBytes === 0}
			onclick={compact}
		>
			Compact database
		</Button>
	{/snippet}
</Card>
