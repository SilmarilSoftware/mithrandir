<script lang="ts">
	import type { components } from '#lib/api/schema.js';
	import Card from '../ui/Card.svelte';
	import { count, duration } from './format.ts';

	type Replies = components['schemas']['UsageReplies'];

	// How chat replied in the period: how long people waited, how many
	// tools each reply used and how many failed.
	let { replies }: { replies: Replies } = $props();

	const r = $derived(replies);
	const stats = $derived([
		...(r.count > r.failed
			? [
					{ label: 'Half took under', value: duration(r.medianMs) },
					{ label: 'Nine in ten under', value: duration(r.p90Ms) }
				]
			: []),
		{ label: 'Tools per reply', value: r.count ? (r.toolCalls / r.count).toFixed(1) : '0' },
		{ label: 'Failed', value: `${count(r.failed)} of ${count(r.count)}` }
	]);
</script>

<Card
	class="min-w-0"
	title="Chat replies"
	description="How long people waited, from sending a message to the end of the reply, and how many tools chat used to answer."
>
	{#if r.count}
		<dl class="grid grid-cols-2 gap-x-6 gap-y-3 text-sm">
			{#each stats as s (s.label)}
				<div>
					<dt class="text-muted-fg">{s.label}</dt>
					<dd class="font-display text-xl font-semibold tabular-nums">{s.value}</dd>
				</div>
			{/each}
		</dl>
	{:else}
		<p class="text-sm text-muted-fg">No chat replies in this period.</p>
	{/if}
</Card>
