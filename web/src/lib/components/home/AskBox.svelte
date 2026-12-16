<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import { plainMentions } from '#lib/components/chat/mentions.ts';
	import { suggestions } from '#lib/home/home.ts';
	import { session } from '#lib/session.svelte.ts';
	import { libraryNames } from '#lib/library/names.ts';
	import { defaultLibrary, rememberLibrary, storedLibrary } from '#lib/shell/nav.svelte.ts';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import LibraryPicker from '../ui/LibraryPicker.svelte';

	type Choice = { id: string; title: string; enabled: boolean; serverName?: string };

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
		session.demo ? (session.demo.prompts ?? []).filter((p) => plainMentions(p) === p) : suggestions
	);

	let text = $state('');
	let sending = $state(false);
	let failure = $state('');
	let input: HTMLInputElement | undefined = $state();

	async function ask(e: Event) {
		e.preventDefault();
		const body = text.trim();
		if (!body || !libraryId || sending) return;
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
		class="flex max-w-3xl items-center gap-2 rounded-2xl border bg-surface p-2 sm:pl-5"
	>
		<span class="hidden shrink-0 text-base text-muted-fg sm:inline">Ask about</span>
		<LibraryPicker {libraries} value={libraryId} label="Ask about" onpick={pick} />
		<input
			bind:this={input}
			bind:value={text}
			aria-label={`Ask about ${libraryTitle}`}
			placeholder="a mood, a theme, a person…"
			class="h-11 min-w-0 flex-1 bg-transparent text-base placeholder:text-muted-fg focus:outline-none"
		/>
		<Button
			type="submit"
			class="h-11 rounded-xl px-5"
			disabled={sending || !text.trim() || !libraryId}
		>
			Ask
		</Button>
	</form>
	<div class="flex flex-wrap gap-2" aria-label="Suggestions" role="group">
		{#each ideas as s (s)}
			<button
				type="button"
				onclick={() => suggest(s)}
				class="rounded-full border px-3.5 py-1.5 text-sm text-muted-fg hover:bg-raised hover:text-fg"
			>
				{s}
			</button>
		{/each}
	</div>
	{#if failure}<ErrorState message={failure} />{/if}
</div>
