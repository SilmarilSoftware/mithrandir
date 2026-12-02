<!--
	Renders a chat reply's Markdown subset (see markdown.ts) as Svelte nodes.
	Never {@html}: model output is untrusted, so every piece of text goes
	through Svelte's escaping.
-->
<script lang="ts">
	import { parseMarkdown, type Block, type Inline, type List } from './markdown';

	let { text, class: className = '' }: { text: string; class?: string } = $props();

	const blocks = $derived(parseMarkdown(text));
</script>

{#snippet inlines(nodes: Inline[])}
	{#each nodes as n, i (i)}
		{#if n.kind === 'text'}{n.text}{:else if n.kind === 'strong'}<strong class="font-semibold">
				{@render inlines(n.children)}
			</strong>{:else if n.kind === 'em'}<em>
				{@render inlines(n.children)}
			</em>{:else if n.kind === 'code'}<code
				class="rounded-sm bg-muted px-1 py-0.5 text-[0.9em] break-words"
			>
				{n.text}
			</code>{:else}<br />{/if}
	{/each}
{/snippet}

{#snippet list(l: List)}
	{#if l.ordered}
		<ol start={l.start === 1 ? undefined : l.start} class="flex list-decimal flex-col gap-1 pl-6">
			{@render items(l)}
		</ol>
	{:else}
		<ul class="flex list-disc flex-col gap-1 pl-6">
			{@render items(l)}
		</ul>
	{/if}
{/snippet}

{#snippet items(l: List)}
	{#each l.items as item, i (i)}
		<li class="pl-1">
			{@render inlines(item.inlines)}
			{#if item.list}<div class="mt-1">{@render list(item.list)}</div>{/if}
		</li>
	{/each}
{/snippet}

{#snippet block(b: Block)}
	{#if b.kind === 'list'}
		{@render list(b)}
	{:else if b.heading}
		<p><strong class="font-semibold">{@render inlines(b.inlines)}</strong></p>
	{:else}
		<p>{@render inlines(b.inlines)}</p>
	{/if}
{/snippet}

<div class="flex min-w-0 flex-col gap-3 leading-relaxed break-words {className}">
	{#each blocks as b, i (i)}{@render block(b)}{/each}
</div>
