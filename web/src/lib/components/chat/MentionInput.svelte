<script lang="ts">
	import { tick } from 'svelte';
	import { api } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { countOf } from '#lib/library/nouns.ts';
	import { cn } from '#lib/utils.ts';
	import Poster from '../poster/Poster.svelte';
	import {
		insertMention,
		matchMentions,
		mentionQuery,
		mentionTitle,
		shiftMentions,
		type Mention
	} from './mentions';

	type Output = components['schemas']['OutputSummary'];

	// The chat composer's text box. Typing @ offers the chat library's
	// collections and playlists (those the user may see), narrowed by what
	// follows it. It works like an ARIA combobox but keeps the textbox role
	// of a multi-line box: it keeps focus, Up and Down move, Enter or Tab
	// picks, Escape closes. A picked one shows
	// as @Title and is added to `mentions`, which the sender encodes. Enter
	// with the list closed sends; Shift+Enter breaks the line.
	let {
		value = $bindable(''),
		mentions = $bindable([]),
		element = $bindable(),
		libraryId,
		library = 'this library',
		mediaType,
		welcome = false,
		placeholder = '',
		onsubmit,
		class: className = ''
	}: {
		value?: string;
		mentions?: Mention[];
		element?: HTMLTextAreaElement;
		libraryId: string;
		/** The library's title, for the list's empty state. */
		library?: string;
		/** The library's media type, for its words: films or shows. */
		mediaType?: string;
		/** In an empty chat the composer sits halfway down the screen. */
		welcome?: boolean;
		placeholder?: string;
		onsubmit: (e: Event) => void;
		/** Classes for the text box, merged over its own. */
		class?: string;
	} = $props();

	const listId = $props.id();
	// Each library's outputs, loaded on its first @; a failed load offers none.
	let loaded = $state<Record<string, Output[]>>({});
	let query = $state<{ start: number; query: string } | null>(null);
	// Escape closes the list until another @ is typed.
	let dismissed = $state(-1);
	let active = $state(0);

	const outputs = $derived(loaded[libraryId]);
	const options = $derived(query && outputs ? matchMentions(outputs, query.query) : []);
	const open = $derived(query !== null && query.start !== dismissed && outputs !== undefined);
	// Past a space the user may just be writing on, so an empty list hides.
	const empty = $derived(open && options.length === 0 && !query?.query.includes(' '));
	const showing = $derived(open && (options.length > 0 || empty));
	const optionId = (i: number) => `${listId}-option-${i}`;

	// Libraries whose list is on its way; not state, as nothing shows it.
	const loading: Record<string, boolean> = {};
	async function load(id: string) {
		if (!id || loaded[id] || loading[id]) return;
		loading[id] = true;
		const { data } = await api.GET('/api/v1/libraries/{id}/outputs', {
			params: { path: { id } }
		});
		loading[id] = false;
		loaded[id] = data?.outputs ?? [];
	}

	// The text as the mentions last saw it, so an edit moves them along.
	let seen = '';
	// Suggestions and edits to queued messages set the text and its mentions
	// together from outside the textbox. The next keystroke starts there.
	$effect(() => {
		seen = value;
	});

	export async function mention() {
		dismissed = -1;
		if (!value.endsWith('@')) value += value && !/\s$/.test(value) ? ' @' : '@';
		await tick();
		element?.focus();
		element?.setSelectionRange(value.length, value.length);
		update();
	}

	function update() {
		if (value !== seen) [mentions, seen] = [shiftMentions(seen, value, mentions), value];
		const caret = element?.selectionStart ?? value.length;
		query = mentionQuery(value, caret);
		// An @ already picked stays closed, unless an edit undid the pick.
		if (query && mentions.some((m) => m.start === query?.start)) query = null;
		if (query && query.start !== dismissed) void load(libraryId);
		if (!query) dismissed = -1;
		active = 0;
	}

	async function pick(o: Output) {
		if (!query) return;
		if (value !== seen) [mentions, seen] = [shiftMentions(seen, value, mentions), value];
		const next = insertMention(
			value,
			query.start,
			element?.selectionStart ?? value.length,
			o.title
		);
		mentions = [
			...shiftMentions(value, next.text, mentions),
			{ id: o.id, title: mentionTitle(o.title), start: query.start }
		];
		[value, seen] = [next.text, next.text];
		query = null;
		await tick();
		element?.focus();
		element?.setSelectionRange(next.caret, next.caret);
	}

	// Enter that confirms a character in an input method (Japanese, Chinese,
	// Korean) neither picks nor sends; keyCode 229 covers browsers that
	// report the composition that way.
	function onkeydown(e: KeyboardEvent) {
		const composing = e.isComposing || e.keyCode === 229;
		if (showing && options.length > 0) {
			if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
				e.preventDefault();
				const step = e.key === 'ArrowDown' ? 1 : -1;
				active = (active + step + options.length) % options.length;
				document.getElementById(optionId(active))?.scrollIntoView?.({ block: 'nearest' });
				return;
			}
			if ((e.key === 'Enter' || e.key === 'Tab') && !e.shiftKey && !composing) {
				e.preventDefault();
				void pick(options[active]);
				return;
			}
		}
		if (showing && e.key === 'Escape') {
			e.preventDefault();
			dismissed = query?.start ?? -1;
			return;
		}
		if (e.key !== 'Enter' || e.shiftKey || composing) return;
		onsubmit(e);
	}

	const kind = (o: Output) => (o.kind === 'collection' ? 'Collection' : 'Playlist');
</script>

<textarea
	bind:this={element}
	bind:value
	{onkeydown}
	oninput={update}
	onclick={update}
	onkeyup={(e) => ['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(e.key) && update()}
	onblur={() => (query = null)}
	aria-label="Message"
	aria-autocomplete="list"
	aria-controls={showing ? listId : undefined}
	aria-activedescendant={showing && options.length > 0 ? optionId(active) : undefined}
	{placeholder}
	rows="1"
	class={cn(
		'field-sizing-content max-h-40 min-h-11 min-w-0 flex-1 resize-none bg-transparent px-1 py-2.5 placeholder:text-muted-fg focus:outline-none',
		welcome && 'col-span-full w-full',
		className
	)}></textarea>

<!-- Above the whole composer, which is the positioned parent. -->
{#if showing}
	<div
		class="absolute inset-x-0 bottom-full mb-2 overflow-hidden rounded-lg border bg-surface shadow-lg"
	>
		<p class="border-b px-3 py-2 text-xs text-muted-fg">
			{#if empty}
				{outputs?.length
					? `Nothing in ${library} is called “${query?.query}”.`
					: `${library} has no collections or playlists from Mithrandir yet.`}
			{:else}
				Collections and playlists in {library}
			{/if}
		</p>
		<ul
			id={listId}
			role="listbox"
			aria-label="Mention"
			class={['overflow-y-auto py-1', welcome ? 'max-h-[min(20dvh,14rem)]' : 'max-h-72']}
		>
			{#each options as o, i (o.id)}
				<!-- The text box owns the keyboard (aria-activedescendant), so an
			     option only needs a pointer handler. -->
				<!-- svelte-ignore a11y_click_events_have_key_events -->
				<li
					id={optionId(i)}
					role="option"
					aria-selected={i === active}
					class={cn(
						'flex cursor-pointer items-center gap-3 px-3 py-2 text-sm',
						i === active && 'bg-raised'
					)}
					onmousedown={(e) => e.preventDefault()}
					onmousemove={() => (active = i)}
					onclick={() => void pick(o)}
				>
					{#if o.posters?.length}
						<Poster
							itemId={o.posters[0].id}
							title={o.posters[0].title}
							sizes="2rem"
							class="w-8 shrink-0 rounded-sm"
						/>
					{:else}
						<span
							aria-hidden="true"
							class="flex aspect-[2/3] w-8 shrink-0 items-center justify-center rounded-sm bg-muted text-muted-fg"
						>
							@
						</span>
					{/if}
					<span class="flex min-w-0 flex-1 flex-col">
						<span class="truncate font-medium">{o.title}</span>
						<span class="text-xs text-muted-fg">{kind(o)} · {countOf(o.itemCount, mediaType)}</span>
					</span>
				</li>
			{/each}
		</ul>
	</div>
{/if}
