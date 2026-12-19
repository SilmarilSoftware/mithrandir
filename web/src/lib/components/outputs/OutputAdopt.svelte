<script lang="ts">
	import { refreshAll } from '$app/navigation';
	import { api, problemDetail } from '#lib/api/client.ts';
	import { collectionMeta, type AdoptableRow } from '#lib/outputs/collections.ts';
	import PosterStack from '../poster/PosterStack.svelte';
	import Button from '../ui/Button.svelte';
	import { toast } from '../ui/toast.svelte';

	// Collections and playlists made in Plex that Mithrandir could manage, in
	// any library, as cards or rows. Adopting one records the titles Plex holds
	// in it now; nothing is written to Plex. Hidden when there is nothing to
	// adopt.
	let {
		adoptable,
		showLibrary = false,
		list = false,
		onadopted = () => refreshAll()
	}: {
		adoptable: AdoptableRow[];
		/** Name each one's library, for a page that shows every library. */
		showLibrary?: boolean;
		list?: boolean;
		onadopted?: () => Promise<void> | void;
	} = $props();

	let busy = $state('');
	let failure = $state('');

	const key = (a: AdoptableRow) => `${a.libraryId}:${a.kind}:${a.ratingKey}`;

	async function adopt(a: AdoptableRow) {
		busy = key(a);
		failure = '';
		const { data, error } = await api.POST('/api/v1/libraries/{id}/outputs', {
			params: { path: { id: a.libraryId } },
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
	<section aria-labelledby="adopt-heading" class="flex flex-col gap-3">
		<div class="flex flex-col gap-1">
			<h2 id="adopt-heading" class="text-lg font-semibold">Made in Plex</h2>
			<p class="text-sm text-muted-fg">
				Adopt one to manage it here without changing Plex. If it changes in Plex later, Mithrandir
				shows you what differs and lets you choose which side to keep.
			</p>
		</div>
		{#if failure}
			<p role="alert" class="text-sm text-danger">{failure}</p>
		{/if}
		<ul
			aria-label="Made in Plex"
			class={list ? 'divide-y border-y' : 'grid gap-3 sm:grid-cols-2 lg:grid-cols-3'}
		>
			{#each adoptable as a (key(a))}
				<li
					aria-label={a.title}
					class={['flex items-center gap-3 py-2', !list && 'rounded-lg bg-surface px-3']}
				>
					<span aria-hidden="true" class="flex w-16 shrink-0">
						<PosterStack items={a.posters ?? []} total={a.itemCount} max={3} size="sm" />
					</span>
					<span class="flex min-w-0 flex-1 flex-col gap-0.5">
						<span class="line-clamp-2 text-sm font-medium wrap-anywhere">{a.title}</span>
						<span class="text-xs wrap-anywhere text-muted-fg">
							{collectionMeta(a, showLibrary)}
						</span>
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
