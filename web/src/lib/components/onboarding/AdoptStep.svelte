<script lang="ts">
	import { resolve } from '$app/paths';
	import { untrack } from 'svelte';
	import type { components } from '#lib/api/schema.js';
	import { countOf } from '#lib/library/nouns.ts';
	import type { SetupFlow } from '#lib/onboarding/flow.svelte.ts';
	import {
		adoptGroups,
		adoptKey as key,
		kinds,
		pickedText,
		things
	} from '#lib/onboarding/adopt.ts';
	import PosterStack from '../poster/PosterStack.svelte';
	import Badge from '../ui/Badge.svelte';
	import Button from '../ui/Button.svelte';
	import Progress from '../ui/Progress.svelte';
	import { toast } from '../ui/toast.svelte';

	type Adoptable = components['schemas']['LibraryAdoptable'];

	let { flow, oncontinue }: { flow: SetupFlow; oncontinue: () => void } = $props();

	// The libraries' syncs fill the list, so it is read again when the step
	// opens and when they finish.
	const synced = $derived(flow.synced);
	$effect(() => {
		void synced;
		untrack(() => void flow.loadAdoptable());
	});

	const rows = $derived(flow.adoptable ?? []);
	// Reading the list with nothing in it yet: the syncs finishing read it
	// again, and until that answers an empty list would wrongly say there is
	// nothing to adopt.
	const listing = $derived(
		rows.length === 0 &&
			(flow.adoptableLoading || (flow.adoptable === null && !flow.adoptableFailure))
	);
	// One drawer per library, under a heading per server when there are several.
	const groups = $derived(adoptGroups(rows, flow.libraries, flow.servers));

	// Everything starts selected, including what a later sync adds, so the
	// step keeps the ones the user left out rather than the ones picked.
	let unpicked = $state<string[]>([]);
	const on = (a: Adoptable) => !unpicked.includes(key(a));
	const picked = $derived(rows.filter(on));
	const pick = (a: Adoptable, yes: boolean) =>
		(unpicked = yes ? unpicked.filter((k) => k !== key(a)) : [...unpicked, key(a)]);
	function pickAll(list: Adoptable[], yes: boolean) {
		const keys = list.map(key);
		const rest = unpicked.filter((k) => !keys.includes(k));
		unpicked = yes ? rest : [...rest, ...keys];
	}

	// Drawers start closed; the user opens the ones to pick through.
	let open = $state<string[]>([]);
	const toggle = (id: string) =>
		(open = open.includes(id) ? open.filter((o) => o !== id) : [...open, id]);

	let busy = $state(false);
	// Which one is being adopted now, and how far along the run is.
	let adopting = $state<{ key: string; title: string; at: number; total: number } | null>(null);
	let failures = $state<Record<string, string>>({});
	const failed = $derived(rows.filter((a) => failures[key(a)]).length);

	// Adopts each picked one in turn, through the same call as Collections'
	// Made in Plex. One that fails says why and the rest still go through;
	// its drawer opens so the reason shows.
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
		const opened = chosen.filter((a) => why[key(a)]).map((a) => a.libraryId);
		open = [...new Set([...open, ...opened])];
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

<!-- Setup's adopt step: what the user already made in Plex, to manage here too, in a
     closed drawer per library. -->
<p class="text-sm">
	Mithrandir can look after the collections and playlists you already made in Plex, alongside its
	own. Adopting changes nothing in Plex. If one of them changes in Plex later, Mithrandir shows you
	what differs and lets you choose which side to keep.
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
		<ul aria-hidden="true" class="flex flex-col gap-2">
			{#each [0, 1] as i (i)}
				<li class="flex items-center gap-3 rounded-lg border px-4 py-3">
					<span class="size-4 shrink-0 rounded bg-muted"></span>
					<span class="flex flex-1 flex-col gap-2">
						<span class="h-3.5 w-1/3 animate-pulse rounded bg-muted"></span>
						<span class="h-3 w-1/4 animate-pulse rounded bg-muted"></span>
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
	<div class="flex flex-wrap items-center gap-x-1 gap-y-1 text-sm">
		<span class="mr-1 text-muted-fg">{picked.length} of {rows.length} selected</span>
		<Button
			variant="ghost"
			size="sm"
			class="px-2"
			disabled={busy || picked.length === rows.length}
			onclick={() => (unpicked = [])}
		>
			Select all
		</Button>
		<Button
			variant="ghost"
			size="sm"
			class="px-2"
			disabled={busy || picked.length === 0}
			onclick={() => (unpicked = rows.map(key))}
		>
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
	<div class="flex flex-col gap-5">
		{#each groups.servers as server (server.server)}
			<div class="flex flex-col gap-2">
				{#if groups.many}
					<p class="flex flex-wrap items-baseline gap-x-2 text-sm">
						<span class="font-semibold">{server.server}</span>
						<span class="text-muted-fg">{server.note}</span>
					</p>
				{/if}
				{#each server.libraries as drawer (drawer.id)}
					{const count = $derived(drawer.rows.filter(on).length)}
					{const broken = $derived(drawer.rows.filter((a) => failures[key(a)]).length)}
					{const shown = $derived(open.includes(drawer.id))}
					<div class="rounded-lg border">
						<div class="flex items-center gap-3 pl-4">
							<input
								type="checkbox"
								aria-label="Select everything in {drawer.name}"
								class="size-4 shrink-0 accent-primary"
								checked={count === drawer.rows.length}
								indeterminate={count > 0 && count < drawer.rows.length}
								disabled={busy}
								onchange={(e) => pickAll(drawer.rows, e.currentTarget.checked)}
							/>
							<button
								type="button"
								aria-expanded={shown}
								aria-controls="adopt-{drawer.id}"
								onclick={() => toggle(drawer.id)}
								class="flex min-w-0 flex-1 items-center gap-3 rounded-r-lg py-3 pr-4 text-left hover:bg-muted/40"
							>
								<span class="flex min-w-0 flex-1 flex-col">
									<span class="truncate text-sm font-medium">{drawer.title}</span>
									<span class="truncate text-xs text-muted-fg">{kinds(drawer.rows)}</span>
								</span>
								{#if broken}
									<span class="shrink-0 text-xs text-danger">{broken} failed</span>
								{/if}
								<span class="shrink-0 text-xs text-muted-fg tabular-nums">
									{pickedText(count, drawer.rows.length)}
								</span>
								<svg
									viewBox="0 0 16 16"
									aria-hidden="true"
									class={[
										'size-4 shrink-0 text-muted-fg transition-transform',
										shown && 'rotate-90'
									]}
									fill="none"
									stroke="currentColor"
									stroke-width="2"
								>
									<path d="M6 3.5 10.5 8 6 12.5" stroke-linecap="round" stroke-linejoin="round" />
								</svg>
							</button>
						</div>
						{#if shown}
							<ul id="adopt-{drawer.id}" aria-label={drawer.name} class="divide-y border-t">
								{#each drawer.rows as a (key(a))}
									<li aria-label={a.title}>
										<label
											class="flex cursor-pointer items-center gap-3 px-4 py-0.5 hover:bg-muted/40"
										>
											<input
												type="checkbox"
												aria-labelledby="adopt-title-{key(a)}"
												class="size-4 shrink-0 accent-primary"
												checked={on(a)}
												disabled={busy}
												onchange={(e) => pick(a, e.currentTarget.checked)}
											/>
											<span aria-hidden="true" class="flex w-14 shrink-0">
												<PosterStack
													items={a.posters ?? []}
													total={a.itemCount}
													max={3}
													size="sm"
												/>
											</span>
											<span class="flex min-w-0 flex-1 flex-col">
												<span class="flex items-center gap-2 text-sm">
													<span id="adopt-title-{key(a)}" class="truncate">{a.title}</span>
													{#if adopting?.key === key(a)}
														<span
															aria-hidden="true"
															class="size-3 shrink-0 animate-spin rounded-full border-2 border-primary border-t-transparent"
														></span>
													{/if}
												</span>
												{#if a.kind === 'playlist'}
													<span class="text-xs text-muted-fg sm:hidden"> Playlist </span>
												{/if}
												{#if failures[key(a)]}
													<span class="text-xs text-danger">{failures[key(a)]}</span>
												{/if}
											</span>
											{#if a.kind === 'playlist'}
												<span class="hidden sm:inline-flex"><Badge>Playlist</Badge></span>
											{/if}
											<span class="w-14 shrink-0 text-right text-xs text-muted-fg tabular-nums">
												{countOf(a.itemCount, a.mediaType)}
											</span>
										</label>
									</li>
								{/each}
							</ul>
						{/if}
					</div>
				{/each}
			</div>
		{/each}
	</div>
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
		<a href={resolve('collections')} class="underline">Collections › Made in Plex</a>.
	</p>
</div>
