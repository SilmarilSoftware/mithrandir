<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { subscribeJobs, type Job } from '#lib/events.ts';
	import { greeting, librariesLine, waitingLine, type HomeLibrary } from '#lib/home/home.ts';
	import { libraryNames } from '#lib/library/names.ts';
	import { refreshNav, offeredLibraries } from '#lib/shell/nav.svelte.ts';
	import EmptyState from '../shell/EmptyState.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import AskBox from './AskBox.svelte';
	import AutoAdded from './AutoAdded.svelte';
	import LibraryTable from './LibraryTable.svelte';
	import ProposalCard from './ProposalCard.svelte';

	type Proposal = components['schemas']['ProposalDetail'] & { libraryTitle: string };
	type Addition = components['schemas']['AutoAddition'];

	let {
		libraries,
		autoAdded = [],
		name,
		admin,
		now = () => new Date()
	}: {
		/** The home summary's libraries, as the page loaded them. */
		libraries: HomeLibrary[];
		/** The home summary's latest automatic additions to collections. */
		autoAdded?: Addition[];
		name: string;
		admin: boolean;
		now?: () => Date;
	} = $props();

	// The event stream keeps this copy current; the prop is the first load.
	// svelte-ignore state_referenced_locally
	let libs = $state([...libraries]);
	// svelte-ignore state_referenced_locally
	let added = $state([...autoAdded]);
	let proposals = $state<Proposal[]>([]);
	let failure = $state('');
	let approving = $state('');

	// Home is about every library: the ask box offers the ones Mithrandir
	// organises (all of them when none is on) and the cards cover every
	// library. The top bar's selection plays no part.
	const choices = $derived(offeredLibraries(libs));
	const names = $derived(libraryNames(libs));

	let loads = 0;
	async function reload() {
		const n = ++loads;
		const { data } = await api.GET('/api/v1/home');
		if (n === loads && data) {
			libs = data.libraries ?? [];
			added = data.autoAdded ?? [];
		}
	}

	// The cards show the six newest staged proposals across all libraries.
	const waitingCards = 6;
	let proposalLoads = 0;
	async function loadProposals() {
		const n = ++proposalLoads;
		const { data } = await api.GET('/api/v1/proposals', {
			params: { query: { state: 'staged', limit: waitingCards } }
		});
		const rows = (data?.proposals ?? []).slice(0, waitingCards);
		const details = await Promise.all(
			rows.map((p) => api.GET('/api/v1/proposals/{id}', { params: { path: { id: p.id } } }))
		);
		if (n !== proposalLoads) return;
		proposals = details.flatMap((d, i) =>
			d.data ? [{ ...d.data, libraryTitle: rows[i].libraryTitle }] : []
		);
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

	// Progress of a job the table shows updates in place; anything else, such as
	// a job starting or ending, reloads the summary.
	function onjob(job: Job) {
		const active = job.status === 'queued' || job.status === 'running';
		// A server's sync is repeated on each of its libraries, so every copy moves.
		const holding = libs.filter((l) => l.jobs?.some((j) => j.id === job.id));
		if (holding.length && active)
			for (const l of holding) l.jobs = (l.jobs ?? []).map((j) => (j.id === job.id ? job : j));
		else void reload();
		// Categorization and the new-media step may have staged proposals.
		if ((job.type === 'proposals.categorize' || job.type === 'outputs.new_media') && !active) {
			void loadProposals();
			void refreshNav();
		}
	}

	$effect(() => subscribeJobs(onjob, () => void reload()));

	$effect(() => void loadProposals());
</script>

<div class="flex flex-col gap-14 py-4">
	<section aria-labelledby="home-ask" class="flex flex-col gap-5">
		<h1 id="home-ask" class="text-3xl leading-tight font-bold tracking-tight sm:text-5xl">
			<span class="hidden sm:inline">{greeting(now(), name)}<br /></span>
			<span class="sm:text-muted-fg">What are we watching?</span>
		</h1>
		{#if choices.length}
			<AskBox libraries={choices} />
		{/if}
	</section>

	{#if failure}<ErrorState message={failure} />{/if}

	{#if libs.length}
		<section aria-labelledby="home-waiting" class="flex flex-col gap-4">
			<div class="flex flex-wrap items-end justify-between gap-3">
				<div class="flex flex-col gap-1">
					<h2 id="home-waiting" class="text-2xl font-semibold">Waiting for you</h2>
					<p class="text-sm text-muted-fg">{waitingLine(libs)}</p>
				</div>
				<div class="flex items-center gap-4">
					<a href={resolve('review')} class="text-sm text-muted-fg hover:text-fg">All proposals</a>
				</div>
			</div>
			{#if added.length}
				<AutoAdded additions={added} onchanged={() => void reload()} />
			{/if}
			{#if proposals.length}
				<div class="grid gap-5 md:grid-cols-2">
					{#each proposals as p (p.id)}
						<ProposalCard
							proposal={p}
							library={names.get(p.libraryId) ?? p.libraryTitle}
							busy={approving === p.id}
							onapprove={() => approve(p)}
						/>
					{/each}
				</div>
			{/if}
		</section>
	{/if}

	<section aria-labelledby="home-libraries" class="flex flex-col gap-4">
		<div class="flex flex-wrap items-end justify-between gap-3">
			<div class="flex flex-col gap-1">
				<h2 id="home-libraries" class="text-2xl font-semibold">Your libraries</h2>
				{#if libs.length}<p class="text-sm text-muted-fg">{librariesLine(libs)}</p>{/if}
			</div>
			{#if admin}
				<a href={resolve('settings/libraries')} class="text-sm text-muted-fg hover:text-fg">
					Manage in Settings
				</a>
			{/if}
		</div>
		{#if libs.length}
			<LibraryTable {libs} {admin} {now} onchanged={() => void reload()} />
		{:else}
			<EmptyState title="No libraries yet">
				<a href={resolve('settings/servers')} class="underline">Connect a Plex server</a> to sync its
				movies.
			</EmptyState>
		{/if}
	</section>
</div>
