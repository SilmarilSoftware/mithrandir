<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { chatsIn, counted, nouns } from '#lib/library/nouns.ts';
	import Poster from '../poster/Poster.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import ItemFacts from './ItemFacts.svelte';

	// A film or show page: a large poster beside its title, year (and a
	// show's seasons and episodes), people, genres, and the proposals and Plex
	// collections it is in. On a phone the poster sits above. Chat is for
	// films only until TV libraries get it.
	let { item }: { item: components['schemas']['ItemDetail'] } = $props();

	const line = $derived(
		[
			item.year || '',
			item.seasons ? counted(item.seasons, 'season') : '',
			item.episodes ? counted(item.episodes, 'episode') : ''
		]
			.filter(Boolean)
			.join(' · ')
	);

	// What the composer of a chat started here says, ready to send or edit.
	const suggestion = 'More like this';

	let starting = $state(false);
	let failure = $state('');

	// Chat about this film or show: a new chat in its library, seeded with it, opened
	// with the suggestion in the composer.
	async function chat() {
		[starting, failure] = [true, ''];
		const { data, error } = await api.POST('/api/v1/libraries/{id}/conversations', {
			params: { path: { id: item.libraryId } },
			body: { seedItemId: item.id }
		});
		if (!data) {
			[starting, failure] = [false, problemDetail(error, 'Could not start a chat.')];
			return;
		}
		await goto(resolve(`chat/${data.id}?prompt=${encodeURIComponent(suggestion)}`));
	}
</script>

<article aria-labelledby="film-title" class="flex flex-col gap-8 sm:flex-row sm:items-start">
	<div class="w-48 shrink-0 sm:w-64">
		<Poster
			itemId={item.id}
			title={item.title}
			sizes="(min-width: 640px) 16rem, 12rem"
			class="rounded-lg shadow-lg"
		/>
	</div>
	<div class="flex min-w-0 flex-1 flex-col gap-6">
		<header class="flex flex-col gap-1">
			<h2 id="film-title" class="text-3xl font-bold tracking-tight">{item.title}</h2>
			{#if line}<p class="text-muted-fg">{line}</p>{/if}
		</header>
		{#if chatsIn(item.mediaType)}
			<div class="flex flex-col gap-3">
				<Button class="self-start" onclick={chat} disabled={starting}>
					Chat about this {nouns(item.mediaType).one}
				</Button>
				{#if failure}<ErrorState message={failure} />{/if}
			</div>
		{/if}
		<ItemFacts {item} />
	</div>
</article>
