<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';
	import { stateLabel, stateTone } from '#lib/proposals/states.ts';
	import Badge from '../ui/Badge.svelte';

	let { item }: { item: components['schemas']['ItemDetail'] } = $props();

	const facts = $derived(
		[
			{ label: 'Directors', values: item.directors },
			{ label: 'Genres', values: item.genres },
			{ label: 'Cast', values: item.cast },
			{ label: 'Collections', values: item.collections }
		].filter((f) => f.values && f.values.length > 0)
	);
	const proposals = $derived(item.proposals ?? []);
</script>

{#if facts.length > 0 || proposals.length > 0}
	<dl class="grid gap-x-6 gap-y-3 sm:grid-cols-[max-content_1fr]">
		{#each facts as fact (fact.label)}
			<dt class="text-sm font-medium text-muted-fg">{fact.label}</dt>
			<dd class="min-w-0 break-words">{fact.values?.join(', ')}</dd>
		{/each}
		{#if proposals.length > 0}
			<dt class="text-sm font-medium text-muted-fg">Proposals</dt>
			<dd class="min-w-0">
				<ul aria-label="Proposals" class="flex flex-col gap-1.5">
					{#each proposals as p (p.id)}
						<li class="flex flex-wrap items-center gap-2">
							<a href={resolve(`review/${p.id}`)} class="hover:underline">{p.title}</a>
							<Badge tone={stateTone[p.state]}>{stateLabel[p.state]}</Badge>
						</li>
					{/each}
				</ul>
			</dd>
		{/if}
	</dl>
{/if}
