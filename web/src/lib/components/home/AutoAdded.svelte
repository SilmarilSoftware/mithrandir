<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '$lib/api/client';
	import type { components } from '$lib/api/schema';
	import Button from '../ui/Button.svelte';
	import { toast } from '../ui/toast.svelte';

	type Addition = components['schemas']['AutoAddition'];

	let {
		additions,
		onchanged
	}: {
		/** The latest films auto-apply rules added, newest first. */
		additions: Addition[];
		/** Runs after an undo was queued, so Home reloads. */
		onchanged: () => void;
	} = $props();

	let undoing = $state('');

	async function undo(a: Addition) {
		undoing = a.id;
		const { error, response } = await api.POST('/api/v1/auto-additions/{id}/undo', {
			params: { path: { id: a.id } }
		});
		undoing = '';
		if (response.ok) toast(`Taking “${a.itemTitle}” back out of “${a.outputTitle}”.`, 'success');
		else toast(problemDetail(error, 'Could not undo the addition.'), 'danger');
		onchanged();
	}
</script>

<div class="flex flex-col gap-2" aria-labelledby="home-auto-added">
	<h3 id="home-auto-added" class="text-sm font-medium text-muted-fg">Added automatically</h3>
	<ul class="flex flex-col divide-y rounded-md border bg-surface">
		{#each additions as a (a.id)}
			<li class="flex items-center justify-between gap-3 px-3 py-2 text-sm">
				<span class="min-w-0 truncate">
					<span class="font-medium">{a.itemTitle}</span>
					<span class="text-muted-fg">joined</span>
					<a
						class="underline-offset-2 hover:underline"
						href={resolve(`/libraries/${a.libraryId}/outputs/${a.outputId}`)}
					>
						{a.outputTitle}
					</a>
				</span>
				<Button
					variant="ghost"
					size="sm"
					disabled={undoing === a.id}
					aria-label={`Undo adding ${a.itemTitle} to ${a.outputTitle}`}
					onclick={() => undo(a)}
				>
					Undo
				</Button>
			</li>
		{/each}
	</ul>
</div>
