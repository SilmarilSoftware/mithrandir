<script lang="ts">
	import { resolve } from '$app/paths';
	import { untrack } from 'svelte';
	import type { components } from '$lib/api/schema';
	import type { SetupFlow } from '$lib/onboarding/flow.svelte';
	import { libraryNames } from '$lib/library/names';
	import { collectionMeta } from '$lib/outputs/collections';
	import PosterStack from '../poster/PosterStack.svelte';
	import Button from '../ui/Button.svelte';
	import Progress from '../ui/Progress.svelte';
	import { toast } from '../ui/toast.svelte';

	type Adoptable = components['schemas']['LibraryAdoptable'];

	let { flow, oncontinue }: { flow: SetupFlow; oncontinue: () => void } = $props();

	const key = (a: Adoptable) => `${a.libraryId}:${a.kind}:${a.ratingKey}`;

	// The libraries' syncs fill the list, so it is read again when the step
	// opens and when First look finishes.
	const synced = $derived(flow.done('first-look'));
	$effect(() => {
		void synced;
		untrack(() => void flow.loadAdoptable());
	});

	const rows = $derived(flow.adoptable ?? []);
	// Reading the list with nothing in it yet: First look finishing reads it
	// again, and until that answers an empty list would wrongly say there is
	// nothing to adopt.
	const listing = $derived(
		rows.length === 0 &&
			(flow.adoptableLoading || (flow.adoptable === null && !flow.adoptableFailure))
	);
	const names = $derived(libraryNames(flow.libraries));
	const groups = $derived.by(() => {
		const out: { id: string; title: string; rows: Adoptable[] }[] = [];
		for (const a of rows) {
			let group = out.find((g) => g.id === a.libraryId);
			if (!group)
				out.push(
					(group = { id: a.libraryId, title: names.get(a.libraryId) ?? a.libraryTitle, rows: [] })
				);
			group.rows.push(a);
		}
		return out;
	});

	// Everything starts selected, including what a later sync adds, so the
	// step keeps the ones the user left out rather than the ones picked.
	let unpicked = $state<string[]>([]);
	const picked = $derived(rows.filter((a) => !unpicked.includes(key(a))));
	const pick = (a: Adoptable, on: boolean) =>
		(unpicked = on ? unpicked.filter((k) => k !== key(a)) : [...unpicked, key(a)]);

	let busy = $state(false);
	// Which one is being adopted now, and how far along the run is.
	let adopting = $state<{ key: string; title: string; at: number; total: number } | null>(null);
	let failures = $state<Record<string, string>>({});
	const failed = $derived(rows.filter((a) => failures[key(a)]).length);

	const plural = (n: number, one: string) => `${n} ${one}${n === 1 ? '' : 's'}`;
	// "2 collections and 1 playlist", naming only the kinds there are.
	function things(list: Adoptable[]): string {
		const collections = list.filter((a) => a.kind === 'collection').length;
		const playlists = list.length - collections;
		return [
			collections ? plural(collections, 'collection') : '',
			playlists ? plural(playlists, 'playlist') : ''
		]
			.filter(Boolean)
			.join(' and ');
	}

	// Adopts each picked one in turn, through the same call as Collections'
	// Made in Plex. One that fails says why and the rest still go through.
	async function adopt() {
		busy = true;
		const chosen = picked;
		const why: Record<string, string> = {};
		for (const [i, a] of chosen.entries()) {
			adopting = { key: key(a), title: a.title, at: i, total: chosen.length };
			const failure = await flow.adopt(a);
			if (failure) why[key(a)] = failure;
		}
		adopting = { key: '', title: '', at: chosen.length, total: chosen.length };
		await flow.loadAdoptable();
		adopting = null;
		failures = why;
		flow.adoptSeen = true;
		busy = false;
		const done = chosen.filter((a) => !why[key(a)]);
		if (done.length) toast(`Mithrandir now manages ${things(done)}.`, 'success');
		if (done.length === chosen.length) oncontinue();
	}

	// Skipping is fine: the step is done once the user has decided.
	function skip() {
		flow.adoptSeen = true;
		oncontinue();
	}
</script>

<!-- Setup's adopt step: what the user already made in Plex, to manage here too. -->
<p class="text-sm">
	Mithrandir can look after the collections and playlists you already made in Plex, alongside its
	own. Adopting changes nothing in Plex; from then on, a sync puts back changes made to them in
	Plex.
</p>

{#if listing}
	<div class="flex flex-col gap-2">
		<p role="status" class="flex items-center gap-2 text-sm text-muted-fg">
			<span
				aria-hidden="true"
				class="size-4 animate-spin rounded-full border-2 border-current border-t-transparent"
			></span>
			Looking for your collections and playlists in Plex…
		</p>
		<ul aria-hidden="true" class="grid gap-2 sm:grid-cols-2">
			{#each [0, 1, 2, 3] as i (i)}
				<li class="flex items-center gap-3 rounded-lg border p-3">
					<span class="size-4 shrink-0 rounded bg-muted"></span>
					<span class="h-12 w-16 shrink-0 animate-pulse rounded-md bg-muted"></span>
					<span class="flex flex-1 flex-col gap-2">
						<span class="h-3.5 w-2/3 animate-pulse rounded bg-muted"></span>
						<span class="h-3 w-1/3 animate-pulse rounded bg-muted"></span>
					</span>
				</li>
			{/each}
		</ul>
	</div>
{:else if flow.adoptableFailure && rows.length === 0}
	<div role="alert" class="flex flex-wrap items-center gap-3 text-sm text-danger">
		<span>{flow.adoptableFailure}</span>
		<Button variant="outline" size="sm" onclick={() => flow.loadAdoptable()}>Try again</Button>
	</div>
{:else if rows.length === 0}
	<p class="text-sm text-muted-fg">
		{#if synced}
			You have no collections or playlists in Plex to adopt.
		{:else}
			They show here once your libraries have synced.
		{/if}
	</p>
{:else}
	<div class="flex flex-wrap items-center gap-2">
		<Button variant="ghost" size="sm" disabled={busy} onclick={() => (unpicked = [])}>
			Select all
		</Button>
		<Button variant="ghost" size="sm" disabled={busy} onclick={() => (unpicked = rows.map(key))}>
			Select none
		</Button>
	</div>
	{#if adopting}
		<div class="flex flex-col gap-2">
			<p role="status" class="text-sm text-muted-fg">
				{adopting.at < adopting.total
					? `Adopting “${adopting.title}” (${adopting.at + 1} of ${adopting.total})…`
					: 'Finishing up…'}
			</p>
			<Progress label="Adopting" value={adopting.at} max={adopting.total} />
		</div>
	{/if}
	{#if failed}
		<p role="alert" class="text-sm text-danger">
			{failed} could not be adopted. Each says why below.
		</p>
	{/if}
	{#each groups as group (group.id)}
		<div class="flex flex-col gap-2">
			<h4 id="adopt-{group.id}" class="text-sm font-semibold">{group.title}</h4>
			<ul aria-labelledby="adopt-{group.id}" class="grid gap-2 sm:grid-cols-2">
				{#each group.rows as a (key(a))}
					<li aria-label={a.title} class="flex min-w-0 items-center gap-3 rounded-lg border p-3">
						<input
							id="adopt-{key(a)}"
							type="checkbox"
							class="size-4 shrink-0 accent-primary"
							checked={!unpicked.includes(key(a))}
							disabled={busy}
							onchange={(e) => pick(a, e.currentTarget.checked)}
						/>
						<span aria-hidden="true" class="flex w-16 shrink-0">
							<PosterStack items={a.posters ?? []} total={a.itemCount} max={3} size="sm" />
						</span>
						<span class="flex min-w-0 flex-1 flex-col gap-0.5">
							<label for="adopt-{key(a)}" class="flex items-center gap-2 text-sm font-medium">
								<span class="truncate">{a.title}</span>
								{#if adopting?.key === key(a)}
									<span
										aria-hidden="true"
										class="size-3 shrink-0 animate-spin rounded-full border-2 border-primary border-t-transparent"
									></span>
								{/if}
							</label>
							<span class="text-xs text-muted-fg">{collectionMeta(a, false)}</span>
							{#if failures[key(a)]}
								<span class="text-xs text-danger">{failures[key(a)]}</span>
							{/if}
						</span>
					</li>
				{/each}
			</ul>
		</div>
	{/each}
{/if}

<div class="flex flex-wrap items-center gap-3">
	{#if rows.length > 0}
		<Button disabled={busy || picked.length === 0} onclick={adopt}>
			{busy ? 'Adopting…' : picked.length ? `Adopt ${things(picked)}` : 'Adopt'}
		</Button>
		<Button variant="outline" disabled={busy} onclick={skip}>
			{flow.adoptSeen ? 'Continue' : 'Skip'}
		</Button>
	{:else}
		<Button variant={synced ? 'primary' : 'outline'} onclick={skip}>
			{synced ? 'Continue' : 'Skip'}
		</Button>
	{/if}
	<p class="text-sm text-muted-fg">
		You can adopt them later under
		<a href={resolve('/collections')} class="underline">Collections › Made in Plex</a>.
	</p>
</div>
