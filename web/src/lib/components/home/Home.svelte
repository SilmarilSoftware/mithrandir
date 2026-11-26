<script lang="ts">
	import { untrack } from 'svelte';
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '$lib/api/client';
	import type { components } from '$lib/api/schema';
	import { subscribeJobs, type Job } from '$lib/events';
	import { categorizing, greeting, waitingLine, type HomeLibrary } from '$lib/home/home';
	import { nav, refreshNav } from '$lib/shell/nav.svelte';
	import PosterGrid from '../poster/PosterGrid.svelte';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import EmptyState from '../shell/EmptyState.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import AskBox from './AskBox.svelte';
	import LibraryCard from './LibraryCard.svelte';
	import ProposalCard from './ProposalCard.svelte';

	type Proposal = components['schemas']['ProposalDetail'];
	type Film = components['schemas']['BrowseItem'];

	let {
		libraries,
		name,
		admin,
		now = () => new Date()
	}: {
		/** The home summary's libraries, as the page loaded them. */
		libraries: HomeLibrary[];
		name: string;
		admin: boolean;
		now?: () => Date;
	} = $props();

	// The event stream keeps this copy current; the prop is the first load.
	// svelte-ignore state_referenced_locally
	let libs = $state([...libraries]);
	let proposals = $state<Proposal[]>([]);
	let shelf = $state<Film[]>([]);
	let failure = $state('');
	let approving = $state('');
	let looking = $state(false);

	// Home is about the library selected in the top bar.
	const lib = $derived(libs.find((l) => l.id === nav.libraryId) ?? libs.find((l) => l.enabled));
	const libId = $derived(lib?.id ?? '');
	const libOn = $derived(!!lib?.enabled);

	let loads = 0;
	async function reload() {
		const n = ++loads;
		const { data } = await api.GET('/api/v1/home');
		if (n === loads && data) libs = data.libraries ?? [];
	}

	// The cards show the newest staged proposals of the selected library.
	let proposalLoads = 0;
	async function loadProposals() {
		const n = ++proposalLoads;
		const id = libId;
		if (!id) return void (proposals = []);
		const { data } = await api.GET('/api/v1/libraries/{id}/proposals', {
			params: { path: { id }, query: { state: 'staged', limit: 4 } }
		});
		const details = await Promise.all(
			(data?.proposals ?? []).map((p) =>
				api.GET('/api/v1/proposals/{id}', { params: { path: { id: p.id } } })
			)
		);
		if (n === proposalLoads) proposals = details.flatMap((d) => (d.data ? [d.data] : []));
	}

	let shelfLoads = 0;
	async function loadShelf() {
		const n = ++shelfLoads;
		const id = libOn ? libId : '';
		if (!id) return void (shelf = []);
		const { data } = await api.GET('/api/v1/libraries/{id}/items', {
			params: { path: { id }, query: { limit: 8 } }
		});
		if (n === shelfLoads) shelf = data?.items ?? [];
	}

	async function approve(p: Proposal) {
		approving = p.id;
		const { error, response } = await api.POST('/api/v1/proposals/{id}/state', {
			params: { path: { id: p.id } },
			body: { state: 'approved' }
		});
		approving = '';
		if (!response.ok) failure = problemDetail(error, 'Could not approve the proposal.');
		void loadProposals();
		void reload();
		void refreshNav();
	}

	async function lookForMore() {
		if (!lib) return;
		looking = true;
		const { error, response } = await api.POST('/api/v1/libraries/{id}/categorize', {
			params: { path: { id: lib.id } }
		});
		looking = false;
		failure = response.ok ? '' : problemDetail(error, 'Could not start auto-categorize.');
		void reload();
	}

	// Progress of a job a card shows updates in place; anything else, such as
	// a job starting or ending, reloads the summary. A categorization ending
	// may have staged new proposals.
	function onjob(job: Job) {
		const active = job.status === 'queued' || job.status === 'running';
		const card = libs.find((l) => l.jobs?.some((j) => j.id === job.id));
		if (card && active) card.jobs = (card.jobs ?? []).map((j) => (j.id === job.id ? job : j));
		else void reload();
		if (job.type === 'proposals.categorize' && !active) {
			void loadProposals();
			void refreshNav();
		}
	}

	$effect(() => subscribeJobs(onjob, () => void reload()));

	// Picking another library in the top bar reloads its cards and posters.
	$effect(() => {
		void libId;
		void libOn;
		untrack(() => {
			void loadProposals();
			void loadShelf();
		});
	});
</script>

<div class="flex flex-col gap-14 py-4">
	<section aria-labelledby="home-ask" class="flex flex-col gap-5">
		<h1 id="home-ask" class="text-3xl leading-tight font-bold tracking-tight sm:text-5xl">
			<span class="hidden sm:inline">{greeting(now(), name)}<br /></span>
			<span class="sm:text-muted-fg">What are we watching?</span>
		</h1>
		{#if lib}
			<AskBox libraryId={lib.id} libraryTitle={lib.title} />
		{/if}
	</section>

	{#if failure}<ErrorState message={failure} />{/if}

	{#if lib}
		<section aria-labelledby="home-waiting" class="flex flex-col gap-4">
			<div class="flex flex-wrap items-end justify-between gap-3">
				<div class="flex flex-col gap-1">
					<h2 id="home-waiting" class="text-2xl font-semibold">Waiting for you</h2>
					<p class="text-sm text-muted-fg">
						{waitingLine(lib)}
						{#if lib.lastCategorize && !categorizing(lib)}
							<RelativeTime at={lib.lastCategorize.finishedAt} {now} />
						{/if}
					</p>
				</div>
				<div class="flex items-center gap-4">
					{#if admin && lib.enabled}
						<Button variant="outline" onclick={lookForMore} disabled={looking || categorizing(lib)}>
							Look for more groups
						</Button>
					{/if}
					<a href={resolve('/review')} class="text-sm text-muted-fg hover:text-fg">All proposals</a>
				</div>
			</div>
			{#if proposals.length}
				<div class="grid gap-5 md:grid-cols-2">
					{#each proposals as p (p.id)}
						<ProposalCard proposal={p} busy={approving === p.id} onapprove={() => approve(p)} />
					{/each}
				</div>
			{/if}
		</section>
	{/if}

	<section aria-labelledby="home-libraries" class="flex flex-col gap-4">
		<h2 id="home-libraries" class="text-2xl font-semibold">Your libraries</h2>
		{#if libs.length}
			<div class="grid gap-5 md:grid-cols-2">
				{#each libs as l (l.id)}
					<LibraryCard lib={l} {admin} {now} onchanged={() => void reload()} />
				{/each}
			</div>
		{:else}
			<EmptyState title="No libraries yet">
				<a href={resolve('/settings/servers')} class="underline">Connect a Plex server</a> to sync its
				movies.
			</EmptyState>
		{/if}
	</section>

	{#if lib && shelf.length}
		<section aria-labelledby="home-shelf" class="flex flex-col gap-4">
			<div class="flex flex-wrap items-baseline justify-between gap-3">
				<h2 id="home-shelf" class="text-2xl font-semibold">From your library</h2>
				<a href={resolve(`/libraries/${lib.id}`)} class="text-sm text-muted-fg hover:text-fg">
					All {lib.itemCount} films
				</a>
			</div>
			<PosterGrid
				items={shelf}
				label="From your library"
				href={(f) => resolve(`/libraries/${lib.id}/items/${f.id}`)}
			/>
		</section>
	{/if}
</div>
