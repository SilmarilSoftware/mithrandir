<script lang="ts">
	import type { components } from '#lib/api/schema.js';
	import Card from '../ui/Card.svelte';
	import { count, percent } from './format.ts';

	type Proposals = components['schemas']['UsageProposals'];

	// The proposals each model drafted and how people decided them.
	let { proposals }: { proposals: Proposals[] } = $props();
</script>

<Card
	class="min-w-0"
	title="Proposals by model"
	description="Collections and playlists each model proposed, and how many people approved. A proposal counts when it is drafted and again when it is decided, so the columns need not add up."
>
	{#if proposals.length}
		<div class="overflow-x-auto">
			<table class="w-full text-left text-sm tabular-nums">
				<caption class="sr-only">Proposals by model in this period</caption>
				<thead class="text-muted-fg">
					<tr>
						<th class="py-2 pr-4 font-medium">Model</th>
						<th class="py-2 pr-4 text-right font-medium">Drafted</th>
						<th class="py-2 pr-4 text-right font-medium">Approved</th>
						<th class="py-2 pr-4 text-right font-medium">Rejected</th>
						<th class="py-2 text-right font-medium">Approval rate</th>
					</tr>
				</thead>
				<tbody>
					{#each proposals as p (p.provider + '\u0000' + p.model)}
						<tr class="border-t">
							<th class="py-2 pr-4 font-normal">
								<span class="block font-medium whitespace-nowrap">{p.model || 'No model'}</span>
								{#if p.provider}<span class="block text-xs text-muted-fg">{p.provider}</span>{/if}
							</th>
							<td class="py-2 pr-4 text-right">{count(p.drafted)}</td>
							<td class="py-2 pr-4 text-right">{count(p.approved)}</td>
							<td class="py-2 pr-4 text-right">{count(p.rejected)}</td>
							<td class="py-2 text-right">{percent(p.approved, p.approved + p.rejected)}</td>
						</tr>
					{/each}
				</tbody>
			</table>
		</div>
	{:else}
		<p class="text-sm text-muted-fg">No proposals in this period.</p>
	{/if}
</Card>
