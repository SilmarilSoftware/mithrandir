<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '$lib/api/client';
	import type { OutputDetail } from '$lib/outputs/drift';
	import Button from '../ui/Button.svelte';

	// Chat about a collection or playlist: a new chat in its library, seeded
	// with its first film and opened with a suggestion in the composer. A
	// chat cannot be seeded with a whole collection, so with no films it
	// opens Chat on the library instead.
	let { output }: { output: OutputDetail } = $props();

	let starting = $state(false);
	let failure = $state('');

	async function chat() {
		const first = output.items?.[0];
		if (!first) {
			await goto(resolve(`/chat?library=${encodeURIComponent(output.libraryId)}`));
			return;
		}
		[starting, failure] = [true, ''];
		const { data, error } = await api.POST('/api/v1/libraries/{id}/conversations', {
			params: { path: { id: output.libraryId } },
			body: { seedItemId: first.id }
		});
		if (!data) {
			[starting, failure] = [false, problemDetail(error, 'Could not start a chat.')];
			return;
		}
		const prompt = `More films that fit “${output.title}”`;
		await goto(resolve(`/chat/${data.id}?prompt=${encodeURIComponent(prompt)}`));
	}
</script>

<Button variant="outline" onclick={chat} disabled={starting}>Chat about it</Button>
{#if failure}
	<p role="alert" class="basis-full text-sm text-danger">{failure}</p>
{/if}
