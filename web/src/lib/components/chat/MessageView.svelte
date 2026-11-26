<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '$lib/api/schema';
	import { session } from '$lib/session.svelte';
	import type { ToolLine, Turn } from './turn';

	type Message = components['schemas']['ChatMessageJSON'];

	let { messages, turn }: { messages: Message[]; turn: Turn | null } = $props();

	// Tool results stay out of view; the calls show as compact lines.
	const shown = $derived(messages.filter((m) => m.role !== 'tool'));
	const live = $derived(turn && !turn.done ? turn : null);
	// Admins can open what each turn sent to the model.
	const admin = $derived(session.user?.role === 'admin');
</script>

{#snippet tools(lines: ToolLine[])}
	<ul class="flex flex-col gap-0.5 text-xs text-muted-fg">
		{#each lines as line, i (i)}
			<li>
				{line.done ? '✓' : '…'}
				<span class="font-mono">{line.tool}</span>{#if line.summary}: {line.summary}{/if}
			</li>
		{/each}
	</ul>
{/snippet}

<ol aria-label="Messages" class="flex flex-col gap-3">
	{#each shown as m (m.id)}
		<li
			aria-label={m.role === 'user' ? 'You' : 'Mithrandir'}
			class={m.role === 'user'
				? 'self-end rounded-lg bg-primary px-3 py-2 text-primary-fg'
				: 'flex flex-col gap-1 self-start'}
		>
			{#if m.toolCalls?.length}
				{@render tools(m.toolCalls.map((c) => ({ tool: c.name, summary: '', done: true })))}
			{/if}
			{#if m.text}<p class="whitespace-pre-wrap">{m.text}</p>{/if}
			{#if admin && m.role === 'user'}
				<a
					href={resolve(`/admin/chat-turns/${m.id}`)}
					class="text-xs underline opacity-80 hover:opacity-100"
				>
					Debug
				</a>
			{/if}
		</li>
	{/each}
	{#if live}
		<li aria-label="Reply in progress" aria-busy="true" class="flex flex-col gap-1 self-start">
			{@render tools(live.tools)}
			{#if live.text}
				<p class="whitespace-pre-wrap">{live.text}</p>
			{:else}
				<p class="text-sm text-muted-fg">Thinking…</p>
			{/if}
		</li>
	{/if}
</ol>
