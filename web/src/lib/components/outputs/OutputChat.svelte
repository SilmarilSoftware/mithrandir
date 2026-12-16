<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import { nouns } from '#lib/library/nouns.ts';
	import type { OutputDetail } from '#lib/outputs/drift.ts';
	import Button from '../ui/Button.svelte';

	// Chat about a collection or playlist: a new chat in its library, seeded
	// with it, so the chat model knows which one "this collection" means and
	// can draft films or shows to add to it, opened with a suggestion in the
	// composer.
	let { output }: { output: OutputDetail } = $props();

	let starting = $state(false);
	let failure = $state('');

	async function chat() {
		[starting, failure] = [true, ''];
		const { data, error } = await api.POST('/api/v1/libraries/{id}/conversations', {
			params: { path: { id: output.libraryId } },
			body: { seedOutputId: output.id }
		});
		if (!data) {
			[starting, failure] = [false, problemDetail(error, 'Could not start a chat.')];
			return;
		}
		const prompt = `More ${nouns(output.mediaType).many} that fit “${output.title}”`;
		await goto(resolve(`chat/${data.id}?prompt=${encodeURIComponent(prompt)}`));
	}
</script>

<Button variant="outline" onclick={chat} disabled={starting}>Chat about it</Button>
{#if failure}
	<p role="alert" class="basis-full text-sm text-danger">{failure}</p>
{/if}
