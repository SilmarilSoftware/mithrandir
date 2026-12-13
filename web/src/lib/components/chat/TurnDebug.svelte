<script lang="ts">
	import type { components } from '#lib/api/schema.js';
	import Badge from '#lib/components/ui/Badge.svelte';
	import Card from '#lib/components/ui/Card.svelte';

	type Debug = components['schemas']['ChatTurnDebugJSON'];
	type Message = components['schemas']['ChatTurnMessage'];

	let {
		debug,
		full = true
	}: {
		debug: Debug;
		/**
		 * Shows the prompt, tools and conversation open. A snapshot's earlier
		 * turns fold them, since the last turn sent them again.
		 */
		full?: boolean;
	} = $props();

	const rounds = $derived(debug.rounds ?? []);
	const input = $derived(rounds.reduce((n, r) => n + r.inputTokens, 0));
	const output = $derived(rounds.reduce((n, r) => n + r.outputTokens, 0));
	const cacheRead = $derived(rounds.reduce((n, r) => n + r.cacheReadTokens, 0));
	const cacheWrite = $derived(rounds.reduce((n, r) => n + r.cacheWriteTokens, 0));
	// Input tokens read from and written to the host's prompt cache, which
	// are part of the input tokens and cost less and more than the rest.
	const cached = (read: number, write: number) =>
		read || write
			? `, of the input ${read} read from the prompt cache and ${write} written to it`
			: '';
	const json = (v: unknown) => JSON.stringify(v, null, 2);
</script>

{#snippet message(m: Message)}
	<div class="flex flex-col gap-1 border-l-2 pl-3">
		<span class="text-xs font-medium text-muted-fg uppercase">{m.role}</span>
		{#if m.text}<p class="text-sm whitespace-pre-wrap">{m.text}</p>{/if}
		{#each m.toolCalls ?? [] as c (c.id)}
			<pre class="overflow-x-auto text-xs">call {c.name} {json(c.input)}</pre>
		{/each}
		{#each m.toolResults ?? [] as r (r.callId)}
			<pre class="overflow-x-auto text-xs">result {r.name} {json(r.output)}</pre>
		{/each}
	</div>
{/snippet}

<div class="flex flex-col gap-4">
	<p class="text-sm text-muted-fg" data-testid="turn-totals">
		{rounds.length} model {rounds.length === 1 ? 'call' : 'calls'}, {input} input and {output} output
		tokens{cached(cacheRead, cacheWrite)}
	</p>
	{#if debug.error}
		<p class="rounded-md bg-danger-soft p-3 text-sm text-danger" role="alert">{debug.error}</p>
	{/if}
	{#snippet prompt()}
		<Card title="System prompt">
			<pre class="text-xs whitespace-pre-wrap">{debug.system}</pre>
		</Card>
		<Card title="Tools">
			<ul class="flex flex-wrap gap-2" aria-label="Tools">
				{#each debug.tools ?? [] as name (name)}<li><Badge>{name}</Badge></li>{/each}
			</ul>
		</Card>
		<Card title="Conversation sent" description="After budgeting, as the first call sent it.">
			{#each debug.messages ?? [] as m, i (i)}{@render message(m)}{/each}
		</Card>
	{/snippet}
	{#if full}
		{@render prompt()}
	{:else}
		<details class="flex flex-col gap-4">
			<summary class="cursor-pointer text-sm text-muted-fg hover:text-fg">
				Prompt, tools and conversation sent
			</summary>
			<div class="mt-4 flex flex-col gap-4">{@render prompt()}</div>
		</details>
	{/if}
	{#each rounds as r, i (i)}
		<Card
			title="Call {i + 1}"
			description="{r.inputTokens} input, {r.outputTokens} output tokens{cached(
				r.cacheReadTokens,
				r.cacheWriteTokens
			)}"
		>
			{#if r.request?.length}
				<p class="text-xs text-muted-fg">Sent without tools, instead of the conversation:</p>
				{#each r.request as m, j (j)}{@render message(m)}{/each}
			{/if}
			{@render message(r.reply)}
			{#if r.results?.length}
				{@render message({ role: 'tool', text: '', toolCalls: [], toolResults: r.results })}
			{/if}
		</Card>
	{/each}
</div>
