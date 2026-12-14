<script lang="ts">
	import type { components } from '#lib/api/schema.js';
	import ConversationList from '#lib/components/chat/ConversationList.svelte';
	import MessageView from '#lib/components/chat/MessageView.svelte';
	import Wizard from '#lib/components/shell/Wizard.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import LibraryPicker from '#lib/components/ui/LibraryPicker.svelte';
	import { suggestions } from '#lib/home/home.ts';
	import ModelMenu from './ModelMenu.svelte';
	import { chatModels } from './data';

	type Message = components['schemas']['ChatMessageJSON'];
	type Library = components['schemas']['Library'];
	type Conversation = components['schemas']['ConversationInLibrary'];

	// v: 'a' puts the model beside Send, inside the box; 'b' under the box.
	// state: welcome (a new chat), menu (welcome with the list open), convo
	// (a conversation that switched model), convomenu (the list open there).
	let {
		v,
		state,
		admin = false
	}: {
		v: 'a' | 'b';
		state: 'welcome' | 'menu' | 'convo' | 'convomenu';
		admin?: boolean;
	} = $props();

	const welcome = $derived(state === 'welcome' || state === 'menu');
	const open = $derived(state === 'menu' || state === 'convomenu');
	const current = $derived(welcome ? chatModels[0] : chatModels[1]);

	const libraries = [
		{ id: 'movies', title: 'Movies', enabled: true, itemCount: 1036, mediaType: 'movie' },
		{ id: 'kids', title: 'Kids films', enabled: true, itemCount: 212, mediaType: 'movie' }
	] as unknown as Library[];

	const now = new Date('2026-12-13T19:50:00-08:00');
	const at = (min: number) => new Date(now.getTime() - min * 60_000).toISOString();
	const conversations: Conversation[] = [
		['c1', 'Silent comedies for a quiet night', 4],
		['c2', 'Heist films with a twist', 180],
		['c3', 'Middle-earth marathon order', 60 * 26],
		['c4', 'Films under 90 minutes', 60 * 50]
	].map(([id, title, min]) => ({
		id: id as string,
		title: title as string,
		libraryId: 'movies',
		libraryTitle: 'Movies',
		createdAt: at(min as number),
		updatedAt: at(min as number)
	}));

	const msg = (id: string, role: Message['role'], text: string, extra: Partial<Message> = {}) =>
		({
			id,
			role,
			text,
			createdAt: at(3),
			inputTokens: 0,
			outputTokens: 0,
			toolCalls: null,
			toolResults: null,
			...extra
		}) as Message;

	const first: Message[] = [
		msg('u1', 'user', 'Something silent and funny'),
		msg('a1', 'assistant', '', {
			toolCalls: [{ id: 't1', name: 'filter_library', input: { genre: 'Comedy', yearTo: 1929 } }]
		}),
		msg('r1', 'tool', '', {
			toolResults: [{ callId: 't1', name: 'filter_library', output: { total: 7 } }]
		}),
		msg(
			'a2',
			'assistant',
			'You have seven silent comedies. For a quiet night I would start with **The General** (1926), then **Safety Last!** (1923) if you want something lighter. **The Kid** (1921) is the shortest at 68 minutes.'
		)
	];
	const second: Message[] = [
		msg('u2', 'user', 'Any with Harold Lloyd?'),
		msg('a3', 'assistant', '', {
			toolCalls: [{ id: 't2', name: 'search_library', input: { query: 'Harold Lloyd' } }]
		}),
		msg('r2', 'tool', '', {
			toolResults: [{ callId: 't2', name: 'search_library', output: { total: 2 } }]
		}),
		msg(
			'a4',
			'assistant',
			'Two: **Safety Last!** (1923), with the clock-tower climb, and **The Freshman** (1925).'
		)
	];
</script>

{#snippet chevron()}
	<svg
		aria-hidden="true"
		class="size-3.5 shrink-0 text-muted-fg"
		viewBox="0 0 24 24"
		fill="none"
		stroke="currentColor"
		stroke-width="2.2"
		stroke-linecap="round"
		stroke-linejoin="round"
	>
		<path d="m6 9 6 6 6-6" />
	</svg>
{/snippet}

{#snippet send()}
	<Button type="submit" size="icon" aria-label="Send" class="size-11 rounded-xl" disabled>
		<svg
			aria-hidden="true"
			viewBox="0 0 24 24"
			class="size-5"
			fill="none"
			stroke="currentColor"
			stroke-width="2"
			stroke-linecap="round"
			stroke-linejoin="round"
		>
			<path d="M12 19V5M5 12l7-7 7 7" />
		</svg>
	</Button>
{/snippet}

{#snippet picker()}
	<LibraryPicker
		{libraries}
		value="movies"
		label="Chat about"
		detail={welcome && (v === 'b' || window.innerWidth >= 640) ? '1036 films' : ''}
		class={welcome ? 'max-w-full justify-self-start rounded-full' : ''}
		onpick={() => {}}
	/>
{/snippet}

<!-- The model button: quiet text with a chevron, as other AI chats do. -->
{#snippet model(size: 'base' | 'small', menuBelow: boolean)}
	<span class="ml-auto shrink-0 sm:relative">
		<button
			type="button"
			aria-haspopup="menu"
			aria-expanded={open}
			aria-label="Chat model, {current.name}"
			class={[
				'flex max-w-44 items-center gap-1.5 rounded-xl font-medium hover:bg-raised sm:max-w-none',
				size === 'base'
					? 'h-11 px-2 text-sm sm:px-2.5'
					: 'h-8 px-2 text-sm text-muted-fg hover:text-fg',
				open && 'bg-raised text-fg'
			]}
		>
			<span class="truncate">{current.name}</span>
			{@render chevron()}
		</button>
		{#if open}
			<ModelMenu
				models={chatModels}
				current={current.id}
				{admin}
				class={[
					'absolute inset-x-0 w-auto sm:left-auto sm:w-80',
					menuBelow ? 'top-full mt-2' : 'bottom-full mb-2'
				].join(' ')}
			/>
		{/if}
	</span>
{/snippet}

<div class={!welcome ? 'grid gap-8 md:grid-cols-[15rem_minmax(0,1fr)]' : ''}>
	{#if !welcome}
		<aside class="hidden md:block">
			<ConversationList
				{conversations}
				{libraries}
				current="c1"
				now={() => now}
				ondelete={() => {}}
			/>
		</aside>
	{/if}
	<section
		aria-label="Chat"
		class="flex min-h-[calc(100dvh-12rem)] min-w-0 flex-col md:min-h-[calc(100dvh-7.5rem)]"
	>
		{#if !welcome}
			<header class="-mt-2 flex items-center gap-2 border-b pb-3 md:mt-0 md:gap-3">
				<button
					type="button"
					aria-label="Conversations"
					class="-ml-2 flex h-11 shrink-0 items-center gap-2 rounded-md px-3 text-sm hover:bg-raised md:hidden"
				>
					<svg
						aria-hidden="true"
						viewBox="0 0 24 24"
						class="size-5"
						fill="none"
						stroke="currentColor"
						stroke-width="2"
						stroke-linecap="round"
					>
						<path d="M4 7h16M4 12h16M4 17h10" />
					</svg>
				</button>
				<div class="flex min-w-0 flex-1 flex-col gap-1 md:flex-row md:items-center md:gap-3">
					<h2 class="truncate font-display text-base font-semibold md:text-lg">
						Silent comedies for a quiet night
					</h2>
					<p
						class="truncate text-xs text-muted-fg md:rounded-full md:border md:bg-surface md:px-2.5 md:py-1"
					>
						Movies · 1036 films
					</p>
				</div>
			</header>
		{/if}

		<div
			class={[
				'mx-auto flex w-full flex-col gap-4',
				welcome ? 'mt-auto max-w-2xl py-6' : 'max-w-3xl flex-1 py-6'
			]}
		>
			{#if welcome}
				<Wizard class="mx-auto w-20 text-accent sm:w-24" />
				<h2 class="text-center text-2xl font-semibold tracking-tight text-balance sm:text-4xl">
					What would you like to watch?
				</h2>
			{:else}
				<MessageView messages={first} turn={null} library="Movies" />
				<!-- A model switch mid-chat: one quiet line where it happened. -->
				<p class="flex items-center gap-3 text-xs text-muted-fg" role="note">
					<span class="h-px flex-1 bg-border"></span>
					Switched to {current.name}
					<span class="h-px flex-1 bg-border"></span>
				</p>
				<MessageView messages={second} turn={null} library="Movies" />
			{/if}
		</div>

		<form
			onsubmit={(e) => e.preventDefault()}
			class={[
				'mx-auto w-full',
				welcome
					? 'mb-auto max-w-2xl pb-12'
					: 'sticky bottom-[calc(3.5rem+env(safe-area-inset-bottom))] max-w-3xl bg-bg pt-2 pb-3 md:bottom-0 md:pb-6'
			]}
		>
			<div
				class={[
					'relative gap-2 rounded-2xl border bg-surface',
					welcome
						? v === 'a'
							? 'grid grid-cols-[minmax(0,1fr)_auto_auto] items-center p-3 shadow-sm'
							: 'grid grid-cols-[minmax(0,1fr)_auto] items-center p-3 shadow-sm'
						: v === 'a'
							? 'flex flex-wrap items-end p-2 sm:flex-nowrap'
							: 'flex items-end p-2'
				]}
			>
				{#if !welcome}{@render picker()}{/if}
				<textarea
					aria-label="Message"
					rows="1"
					placeholder={welcome ? 'Ask about a mood, genre or actor…' : 'Reply, or ask for changes…'}
					class={[
						'field-sizing-content max-h-40 min-h-11 min-w-0 flex-1 resize-none bg-transparent px-1 py-2.5 placeholder:text-muted-fg focus:outline-none',
						welcome && 'col-span-full w-full',
						!welcome && v === 'a' && 'order-first basis-full sm:order-none sm:basis-auto'
					]}></textarea>
				{#if welcome}{@render picker()}{/if}
				{#if v === 'a'}{@render model('base', welcome)}{/if}
				{@render send()}
			</div>
			{#if v === 'b'}
				<!-- Under the box: the hint on the left, the model on the right. -->
				<div class="relative mt-2 flex items-center justify-between gap-3 px-1">
					<p class={['text-xs text-muted-fg', !welcome && 'hidden md:block']}>
						{welcome
							? 'Type @ to mention a collection or playlist.'
							: 'Each chat talks to one library. Type @ to name a collection.'}
					</p>
					{@render model('small', welcome)}
				</div>
			{/if}
			{#if welcome}
				<div class="mt-4 flex flex-wrap justify-center gap-2" role="group" aria-label="Suggestions">
					{#each suggestions.slice(0, 3) as idea (idea)}
						<button
							type="button"
							class="min-h-10 rounded-full border px-3.5 text-sm text-muted-fg hover:bg-raised hover:text-fg"
						>
							{idea}
						</button>
					{/each}
				</div>
				{#if v === 'a'}
					<p class="mt-4 text-center text-xs text-muted-fg">
						Type @ to mention a collection or playlist.
					</p>
				{/if}
			{:else if v === 'a'}
				<p class="mt-2 hidden px-1 text-xs text-muted-fg md:block">
					Each chat talks to one library. Picking another library starts a new chat. Type @ to name
					one of its collections or playlists.
				</p>
			{/if}
		</form>
	</section>
</div>
