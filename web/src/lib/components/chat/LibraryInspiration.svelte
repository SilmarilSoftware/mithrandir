<script lang="ts">
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { nouns } from '#lib/library/nouns.ts';
	import Poster from '../poster/Poster.svelte';
	import PosterStack from '../poster/PosterStack.svelte';
	import { mentionTitle, unsendMentions } from './mentions';

	type Item = components['schemas']['ItemSummary'];
	type Output = components['schemas']['OutputSummary'];

	let {
		libraryId,
		itemCount = 0,
		now = () => new Date(),
		mediaType,
		demoPrompts,
		onsuggest,
		disabled = false
	}: {
		libraryId: string;
		itemCount?: number;
		now?: () => Date;
		mediaType?: string;
		demoPrompts?: string[];
		onsuggest: (prompt: string) => void;
		disabled?: boolean;
	} = $props();

	// Rotate one page per local day so large libraries get past the A titles.
	// Overlap the last page with the previous one if it would be short.
	const limit = 12;
	function sampleOffset() {
		if (itemCount <= limit) return 0;
		const date = now();
		const day = Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()) / 86_400_000;
		const page = day % Math.ceil(itemCount / limit);
		return Math.min(page * limit, itemCount - limit);
	}

	// The shelf is optional. A missing set of collections should not hide the
	// films, or vice versa. Cancel both reads when the picker changes.
	let outputs = $state<Output[]>([]);
	let items = $state<Item[]>([]);
	$effect(() => {
		const id = libraryId;
		outputs = [];
		items = [];
		if (!id) return;
		const controller = new AbortController();
		const signal = controller.signal;
		void Promise.all([
			api
				.GET('/api/v1/libraries/{id}/outputs', { params: { path: { id } }, signal })
				.then(({ data }) => data?.outputs ?? [])
				.catch(() => []),
			api
				.GET('/api/v1/libraries/{id}/items', {
					params: { path: { id }, query: { limit, offset: sampleOffset() } },
					signal
				})
				.then(({ data }) => data?.items ?? [])
				.catch(() => [])
		]).then(([groups, titles]) => {
			if (!signal.aborted) [outputs, items] = [groups, titles];
		});
		return () => controller.abort();
	});

	const words = $derived(nouns(mediaType));
	const group = $derived.by(() => {
		const available = outputs.filter((o) => o.libraryId === libraryId && o.posters?.length);
		// Only the exact scripted question can be answered in the public demo.
		if (demoPrompts) {
			for (const prompt of demoPrompts) {
				const id = unsendMentions(prompt).mentions[0]?.id;
				const output = available.find((o) => o.id === id);
				if (output) return { output, prompt };
			}
			return;
		}
		const output = available.find((o) => o.kind === 'collection') ?? available[0];
		if (!output) return;
		const mention = `@[${mentionTitle(output.title)}](output:${output.id})`;
		return { output, prompt: `Which ${words.many} would fit in ${mention}?` };
	});

	// Spread the suggestions across the sample and skip titles already in the stack.
	const picks = $derived.by(() => {
		const covers = group?.output.posters ?? [];
		const pool = items.filter((item) => !covers.some((cover) => cover.id === item.id));
		const n = Math.min(pool.length, group ? 2 : 3);
		if (n < 2) return pool;
		return Array.from({ length: n }, (_, i) => pool[Math.round((i * (pool.length - 1)) / (n - 1))]);
	});

	const card =
		'group flex min-w-0 flex-1 flex-col items-center gap-1 rounded-md p-1 text-center transition-colors hover:bg-raised focus-visible:bg-raised @xl:flex-row @xl:gap-3 @xl:p-2 @xl:text-left';
	const label =
		'line-clamp-2 text-sm font-medium leading-tight wrap-anywhere group-hover:text-accent';
	const hint = 'text-xs text-muted-fg';
</script>

{#snippet cover(item: Item)}
	<Poster
		itemId={item.id}
		title={item.title}
		sizes="2.5rem"
		class="w-10 shrink-0 rounded-sm shadow-sm"
	/>
	<span class="flex min-w-0 flex-col gap-1">
		<span class={label}>{item.title}</span>
		<span class={hint}>{demoPrompts ? `View ${words.one}` : 'More like this'}</span>
	</span>
{/snippet}

{#if group || picks.length}
	<section aria-label="From your library" class="@container mt-6">
		<h3 class="mb-2 flex items-center gap-3 font-sans text-sm font-medium text-muted-fg">
			From your library
			<span class="h-px flex-1 bg-border"></span>
		</h3>
		<div class="flex gap-2">
			{#if group}
				{const { output, prompt } = $derived(group)}
				<button
					type="button"
					class={card}
					{disabled}
					aria-label={`Explore ${output.title}`}
					onclick={() => onsuggest(prompt)}
				>
					<span aria-hidden="true" class="isolate flex h-15 shrink-0 items-center">
						<PosterStack items={output.posters ?? []} size="sm" max={3} />
					</span>
					<span class="flex min-w-0 flex-col gap-1">
						<span class={label}>{output.title}</span>
						<span class={hint}>Explore {output.kind}</span>
					</span>
				</button>
			{/if}
			{#each picks as item (item.id)}
				{#if demoPrompts}
					<a
						href={resolve(`libraries/${libraryId}/items/${item.id}`)}
						class={card}
						aria-label={`View ${item.title}`}
					>
						{@render cover(item)}
					</a>
				{:else}
					{const title = $derived(mentionTitle(item.title) + (item.year ? ` (${item.year})` : ''))}
					<button
						type="button"
						class={card}
						{disabled}
						aria-label={`Find more like ${item.title}`}
						onclick={() => onsuggest(`Find more ${words.many} like ${title}.`)}
					>
						{@render cover(item)}
					</button>
				{/if}
			{/each}
		</div>
	</section>
{/if}
