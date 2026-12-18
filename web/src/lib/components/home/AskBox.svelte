<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import { plainMentions } from '#lib/components/chat/mentions.ts';
	import { demoChatRefusal, showDemoRefusal } from '#lib/demo.svelte.ts';
	import { suggestions } from '#lib/home/home.ts';
	import { session } from '#lib/session.svelte.ts';
	import { libraryNames } from '#lib/library/names.ts';
	import { defaultLibrary, rememberLibrary, storedLibrary } from '#lib/shell/nav.svelte.ts';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import LibraryPicker from '../ui/LibraryPicker.svelte';

	type Choice = {
		id: string;
		title: string;
		enabled: boolean;
		mediaType: string;
		serverName?: string;
	};

	// Home's ask box: sending starts a new chat in the picked library and opens
	// it, with the question already on its way. It opens on the library this
	// browser used last, and picking one here becomes that library.
	let { libraries }: { libraries: Choice[] } = $props();

	// svelte-ignore state_referenced_locally
	let picked = $state(defaultLibrary(libraries, storedLibrary()));
	const library = $derived(libraries.find((l) => l.id === picked) ?? libraries[0]);
	const libraryId = $derived(library?.id ?? '');
	const libraryTitle = $derived(libraryNames(libraries).get(libraryId) ?? '');

	function pick(id: string) {
		picked = id;
		rememberLibrary(id);
	}

	// The public demo's chat answers only its own questions. The ask box
	// sends plain text, so it offers those that mention nothing.
	const ideas = $derived(
		session.demo
			? (session.demo.prompts ?? []).filter((p) => plainMentions(p) === p)
			: suggestions(library?.mediaType)
	);

	let text = $state('');
	let sending = $state(false);
	let failure = $state('');
	let input: HTMLTextAreaElement | undefined = $state();

	async function ask(e: Event) {
		e.preventDefault();
		const body = text.trim();
		if (!body || !libraryId || sending) return;
		if (session.demo && !ideas.includes(body)) {
			showDemoRefusal(demoChatRefusal);
			return;
		}
		[sending, failure] = [true, ''];
		const started = await api.POST('/api/v1/libraries/{id}/conversations', {
			params: { path: { id: libraryId } },
			body: {}
		});
		if (!started.data) {
			[sending, failure] = [false, problemDetail(started.error, 'Could not start a chat.')];
			return;
		}
		const id = started.data.id;
		const sent = await api.POST('/api/v1/conversations/{id}/messages', {
			params: { path: { id } },
			body: { text: body }
		});
		sending = false;
		if (!sent.data) {
			failure = problemDetail(sent.error, 'Could not send your question.');
			return;
		}
		await goto(resolve(`chat/${id}`));
	}

	function suggest(s: string) {
		text = s;
		input?.focus();
	}
</script>

<div class="flex flex-col gap-3">
	<form
		onsubmit={ask}
		class="composer grid grid-cols-[minmax(0,1fr)_auto] items-center gap-1 p-2 sm:gap-2 sm:p-2.5 sm:grid-cols-[auto_minmax(0,1fr)_auto]"
	>
		<textarea
			bind:this={input}
			bind:value={text}
			aria-label={`Ask about ${libraryTitle}`}
			rows="1"
			placeholder={session.demo ? 'Try a suggestion below…' : 'Ask about a mood, genre or actor…'}
			class="col-span-full field-sizing-content max-h-40 min-h-11 w-full resize-none bg-transparent px-2 py-2.5 text-base placeholder:text-muted-fg focus:outline-none sm:col-span-1"
			onkeydown={(event) => {
				if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) void ask(event);
			}}></textarea>
		<div class="flex min-w-0 items-center gap-2 sm:order-first sm:border-r sm:pr-3">
			<LibraryPicker
				{libraries}
				value={libraryId}
				label="Ask about"
				onpick={pick}
				class="rounded-full"
			/>
		</div>
		<Button type="submit" class="h-11 px-4" disabled={sending || !text.trim() || !libraryId}>
			{sending ? 'Asking…' : 'Ask'}
			<svg
				aria-hidden="true"
				class="size-4"
				viewBox="0 0 24 24"
				fill="none"
				stroke="currentColor"
				stroke-width="2"
				stroke-linecap="round"
				stroke-linejoin="round"
			>
				<path d="M4 12h16m-7-7 7 7-7 7" />
			</svg>
		</Button>
	</form>
	<div class="flex flex-wrap gap-1.5 sm:gap-2" aria-label="Suggestions" role="group">
		{#each ideas as s (s)}
			<button type="button" onclick={() => suggest(s)} disabled={sending} class="suggestion">
				{s}
			</button>
		{/each}
	</div>
	{#if failure}<ErrorState message={failure} />{/if}
</div>
