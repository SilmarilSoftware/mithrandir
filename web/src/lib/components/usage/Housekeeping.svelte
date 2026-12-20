<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';
	import Card from '../ui/Card.svelte';
	import { plural, size, when } from './format.ts';

	type Housekeeping = components['schemas']['UsageHousekeeping'];

	// Work waiting and the database's upkeep: groups of films no
	// auto-categorize run has judged, films search cannot find yet, and the
	// database's size and last compaction, which Monitoring can start.
	let {
		housekeeping,
		films,
		searchable
	}: { housekeeping: Housekeeping; films: number; searchable: number } = $props();

	const h = $derived(housekeeping);
	const db = $derived(h.database);
</script>

<Card
	class="min-w-0"
	title="Housekeeping"
	description="Work waiting, and the database the app keeps everything in."
>
	<dl class="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-[max-content_1fr]">
		<dt class="text-muted-fg">Waiting for auto-categorize</dt>
		<dd>{h.uncategorized ? `${plural(h.uncategorized, 'group')} of titles` : 'None'}</dd>
		<dt class="text-muted-fg">Not yet searchable</dt>
		<dd>{films > searchable ? plural(films - searchable, 'title') : 'None'}</dd>
		<dt class="text-muted-fg">Database</dt>
		<dd>{size(db.fileBytes)}{db.freeBytes ? `, ${size(db.freeBytes)} of it free` : ''}</dd>
		<dt class="text-muted-fg">Last compacted</dt>
		<dd>
			{h.compactedAt ? when(h.compactedAt) : 'Not in this period'} ·
			<a href={resolve('settings/monitoring')} class="underline">Monitoring</a>
		</dd>
	</dl>
</Card>
