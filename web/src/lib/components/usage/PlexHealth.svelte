<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';
	import Card from '../ui/Card.svelte';
	import BarChart from './BarChart.svelte';
	import { count, duration, plural, when } from './format.ts';

	type Plex = components['schemas']['UsagePlex'];

	// How Mithrandir and Plex kept in step in the period: each server's
	// syncs, the webhook events Plex sent, the films Mithrandir wrote to
	// Plex, and the managed collections and playlists someone has changed in
	// Plex since Mithrandir last wrote them.
	let { plex, buckets, bucketDays }: { plex: Plex; buckets: string[]; bucketDays: number } =
		$props();

	const syncs = $derived(plex.syncs ?? []);
	const webhooks = $derived([{ name: 'Webhook events', values: plex.webhooks ?? [] }]);
	const writes = $derived([
		{ name: 'Added', values: plex.added ?? [] },
		{ name: 'Removed', values: plex.removed ?? [] }
	]);
	const changed = $derived(
		[
			plex.changedCollections ? plural(plex.changedCollections, 'collection') : '',
			plex.changedPlaylists ? plural(plex.changedPlaylists, 'playlist') : ''
		]
			.filter(Boolean)
			.join(' and ')
	);
</script>

<Card
	class="min-w-0"
	title="Plex syncs"
	description="Each server's syncs started in this period that have finished, whole or of one library, however many people synced it."
>
	{#if changed}
		<p class="rounded-lg border border-danger p-3 text-sm">
			<span class="font-medium text-danger">{changed} changed in Plex</span> since Mithrandir last
			wrote {plex.changedCollections + plex.changedPlaylists === 1 ? 'it' : 'them'}.
			<a href={resolve('collections')} class="underline">Open Collections</a> to keep the changes or put
			Mithrandir's version back.
		</p>
	{/if}
	{#if syncs.length}
		<div class="overflow-x-auto">
			<table class="w-full text-left text-sm tabular-nums">
				<caption class="sr-only">Plex syncs in this period</caption>
				<thead class="text-muted-fg">
					<tr>
						<th class="py-2 pr-4 font-medium">Server</th>
						<th class="py-2 pr-4 text-right font-medium">Syncs</th>
						<th class="py-2 pr-4 text-right font-medium">Failed</th>
						<th class="py-2 pr-4 text-right font-medium whitespace-nowrap">Half took under</th>
						<th class="py-2 pr-4 text-right font-medium">Longest</th>
						<th class="py-2 text-right font-medium">Last</th>
					</tr>
				</thead>
				<tbody>
					{#each syncs as s (s.id)}
						<tr class="border-t">
							<th class="py-2 pr-4 font-medium whitespace-nowrap">{s.name}</th>
							<td class="py-2 pr-4 text-right">{count(s.syncs)}</td>
							<td class={['py-2 pr-4 text-right', s.failed > 0 && 'text-danger']}>
								{count(s.failed)}
							</td>
							<td class="py-2 pr-4 text-right whitespace-nowrap">{duration(s.medianMs)}</td>
							<td class="py-2 pr-4 text-right whitespace-nowrap">{duration(s.longestMs)}</td>
							<td class="py-2 text-right whitespace-nowrap">{when(s.lastAt)}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{:else}
		<p class="text-sm text-muted-fg">No syncs in this period.</p>
	{/if}
</Card>

<div class="grid gap-6 lg:grid-cols-2">
	<Card
		class="min-w-0"
		title="Webhook events"
		description="Events Plex sent when movies or shows were added or changed, if a server owner set up the webhook."
	>
		<BarChart label="Webhook events" unit="events" {buckets} {bucketDays} series={webhooks} />
	</Card>
	<Card
		class="min-w-0"
		title="Titles written to Plex"
		description="Movies and shows Mithrandir added to or removed from collections and playlists in Plex, after a person approved."
	>
		<BarChart label="Titles written to Plex" unit="titles" {buckets} {bucketDays} series={writes} />
	</Card>
</div>
