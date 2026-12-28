<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { cn } from '#lib/utils.ts';
	import Input from '../ui/Input.svelte';
	import Poster from '../poster/Poster.svelte';

	type Item = components['schemas']['ItemSummary'];

	// Finds titles in a library as you type, for "Add a film". It follows the
	// ARIA combobox pattern: the input keeps focus, Up and Down move through
	// the results, Enter adds the highlighted one. Titles already in the group
	// stay in the list, marked "Added", so the results are honest.
	let {
		libraryId,
		exclude,
		disabled = false,
		delay = 200,
		onadd
	}: {
		libraryId: string;
		exclude: string[];
		disabled?: boolean;
		/** Milliseconds to wait after the last keystroke before searching. */
		delay?: number;
		onadd: (item: Item) => void;
	} = $props();

	const listId = $props.id();
	let q = $state('');
	let results = $state<Item[] | null>(null);
	let failure = $state('');
	let active = $state(-1);
	let timer: ReturnType<typeof setTimeout> | undefined;
	// Each search gets a number; a reply to anything but the latest is stale.
	let latest = 0;

	const added = (item: Item) => exclude.includes(item.id);
	const open = $derived(results !== null && results.length > 0);
	const optionId = (i: number) => `${listId}-option-${i}`;

	// The next result from `from` in direction `step` that can be added.
	function next(from: number, step: 1 | -1): number {
		const list = results ?? [];
		for (let i = from + step; i >= 0 && i < list.length; i += step) {
			if (!added(list[i])) return i;
		}
		return -1;
	}

	// Keep the highlight on a result that can still be added.
	$effect(() => {
		const list = results ?? [];
		if (active >= 0 && active < list.length && !added(list[active])) return;
		const after = next(active < 0 ? -1 : active, 1);
		active = after >= 0 ? after : next(list.length, -1);
	});

	function oninput() {
		clearTimeout(timer);
		const text = q.trim();
		if (text === '') {
			latest++;
			results = null;
			failure = '';
			return;
		}
		timer = setTimeout(() => void search(text), delay);
	}

	async function search(text: string) {
		const mine = ++latest;
		const { data, error } = await api.GET('/api/v1/libraries/{id}/items', {
			params: { path: { id: libraryId }, query: { q: text, limit: 10 } }
		});
		if (mine !== latest) return;
		failure = data ? '' : problemDetail(error, 'Search failed.');
		results = data?.items ?? [];
		active = -1;
	}

	function add(i: number) {
		const item = results?.[i];
		if (disabled || !item || added(item)) return;
		onadd(item);
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
			event.preventDefault();
			const moved = next(active, event.key === 'ArrowDown' ? 1 : -1);
			if (moved >= 0) active = moved;
		} else if (event.key === 'Enter') {
			event.preventDefault();
			if (active >= 0) add(active);
		}
	}
</script>

<div class="flex flex-col gap-3">
	<Input
		type="text"
		role="combobox"
		bind:value={q}
		{oninput}
		{onkeydown}
		autocomplete="off"
		aria-label="Search the library"
		aria-autocomplete="list"
		aria-expanded={open}
		aria-controls={listId}
		aria-activedescendant={open && active >= 0 ? optionId(active) : undefined}
		placeholder="Start typing a title"
	/>
	{#if failure}
		<p role="alert" class="text-sm text-danger">{failure}</p>
	{:else if results && results.length === 0}
		<p class="text-sm text-muted-fg">No titles match.</p>
	{/if}
	<ul
		id={listId}
		role="listbox"
		aria-label="Search results"
		class={cn('flex max-h-80 flex-col overflow-y-auto rounded-md border', !open && 'hidden')}
	>
		{#each results ?? [] as item, i (item.id)}
			{const isAdded = $derived(added(item))}
			<!-- The input owns the keyboard (aria-activedescendant), so an
			     option only needs a pointer handler. -->
			<!-- svelte-ignore a11y_click_events_have_key_events -->
			<li
				id={optionId(i)}
				role="option"
				aria-selected={i === active}
				aria-disabled={isAdded || disabled}
				class={cn(
					'flex items-center gap-3 px-3 py-2 text-sm',
					isAdded || disabled ? 'text-muted-fg' : 'cursor-pointer',
					i === active && 'bg-muted'
				)}
				onmousedown={(e) => e.preventDefault()}
				onmousemove={() => !isAdded && (active = i)}
				onclick={() => add(i)}
			>
				<Poster itemId={item.id} title={item.title} sizes="2rem" class="w-8 shrink-0 rounded" />
				<span class="min-w-0 flex-1 truncate">
					{item.title}{#if item.year}<span class="text-muted-fg"> ({item.year})</span>{/if}
				</span>
				{#if isAdded}<span class="text-xs">Added</span>{/if}
			</li>
		{/each}
	</ul>
</div>
