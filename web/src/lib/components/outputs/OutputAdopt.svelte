<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { api, problemDetail } from '$lib/api/client';
	import { films, kindLabel, type Adoptable } from '$lib/outputs/drift';
	import PosterStack from '../poster/PosterStack.svelte';
	import Button from '../ui/Button.svelte';
	import { toast } from '../ui/toast.svelte';

	// Collections and playlists made in Plex that Mithrandir could manage.
	// Adopting one records the films Plex holds in it now; nothing is
	// written to Plex. Hidden when there is nothing to adopt.
	let {
		libraryId,
		adoptable,
		onadopted = () => invalidateAll()
	}: {
		libraryId: string;
		adoptable: Adoptable[];
		onadopted?: () => Promise<void> | void;
	} = $props();

	let busy = $state('');
	let failure = $state('');

	const key = (a: Adoptable) => `${a.kind}:${a.ratingKey}`;

	async function adopt(a: Adoptable) {
		busy = key(a);
		failure = '';
		const { data, error } = await api.POST('/api/v1/libraries/{id}/outputs', {
			params: { path: { id: libraryId } },
			body: { kind: a.kind, ratingKey: a.ratingKey }
		});
		busy = '';
		if (!data) {
			failure = problemDetail(error, `Could not adopt “${a.title}”.`);
			return;
		}
		toast(`Mithrandir now manages “${a.title}”.`, 'success');
		await onadopted();
	}
</script>

{#if adoptable.length > 0}
	<section aria-labelledby="adopt-heading" class="mt-8 flex flex-col gap-2">
		<h2 id="adopt-heading" class="text-sm font-semibold">Made in Plex</h2>
		<p class="text-xs text-muted-fg">
			Adopt one to manage it here. Adopting changes nothing in Plex; from then on, a sync puts back
			changes made to it in Plex.
		</p>
		{#if failure}
			<p role="alert" class="text-sm text-danger">{failure}</p>
		{/if}
		<ul aria-label="Made in Plex" class="flex flex-col gap-1">
			{#each adoptable as a (key(a))}
				<li aria-label={a.title} class="flex items-center gap-3 rounded-md p-2.5">
					<span aria-hidden="true" class="flex w-16 shrink-0">
						<PosterStack items={a.posters ?? []} total={a.itemCount} max={3} size="sm" />
					</span>
					<span class="flex min-w-0 flex-1 flex-col gap-0.5">
						<span class="truncate text-sm font-medium">{a.title}</span>
						<span class="text-xs text-muted-fg">{kindLabel[a.kind]} · {films(a.itemCount)}</span>
					</span>
					<Button
						variant="secondary"
						size="sm"
						disabled={busy !== ''}
						aria-label={`Adopt ${a.title}`}
						onclick={() => adopt(a)}
					>
						{busy === key(a) ? 'Adopting…' : 'Adopt'}
					</Button>
				</li>
			{/each}
		</ul>
	</section>
{/if}
