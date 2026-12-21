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
	import { toast } from '../ui/toast.svelte.ts';
	import Horizon from './Horizon.svelte';
	import AskBox from './AskBox.svelte';
	import LibraryTable from './LibraryTable.svelte';
	import ProposalCard from './ProposalCard.svelte';

	type Proposal = components['schemas']['ProposalDetail'] & { libraryTitle: string };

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
	let failure = $state('');
	let approving = $state('');

	// Home is about every library: the ask box offers the libraries
	// Mithrandir organises (all of them when none is on) and the cards cover
	// every library. The top bar's selection plays no part.
	const choices = $derived(offeredLibraries(libs));
	const names = $derived(libraryNames(libs));

	let loads = 0;
	async function reload() {
		const n = ++loads;
		const { data } = await api.GET('/api/v1/home');
		if (n === loads && data) {
			libs = data.libraries ?? [];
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
		failure = '';
		approving = p.id;
		const { error, response } = await api.POST('/api/v1/proposals/{id}/state', {
			params: { path: { id: p.id } },
			body: { state: 'approved' }
		});
		approving = '';
		if (!response.ok) failure = problemDetail(error, 'Could not approve the proposal.');
		else toast(`“${p.title}” approved for later. Nothing changed in Plex.`, 'success');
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

	// An agent over MCP stages proposals outside any job, so the waiting counts
	// in the summary move as well as the cards.
	function onstaged() {
		void reload();
		void loadProposals();
		void refreshNav();
	}

	$effect(() => subscribeJobs(onjob, () => void reload(), onstaged));

	$effect(() => void loadProposals());
</script>

<div class="flex flex-col gap-7 sm:gap-10 sm:py-3">
	<section aria-labelledby="home-ask" class="relative isolate lg:py-2">
		<Horizon />
		<div class="flex max-w-2xl flex-col gap-3 sm:gap-4 lg:w-7/12">
			<h1
				id="home-ask"
				class="text-3xl leading-tight font-bold tracking-tight max-sm:w-[60%] sm:text-4xl lg:text-5xl"
			>
				<span
					class="mb-1 block font-sans text-sm font-medium tracking-normal wrap-anywhere text-muted-fg sm:mb-2 sm:text-base"
				>
					{greeting(now(), name)}
				</span>
				What are we watching?
			</h1>
			{#if choices.length}
				<AskBox libraries={choices} />
			{/if}
		</div>
	</section>

	{#if failure}<ErrorState message={failure} />{/if}

	{#if libs.length}
		<section aria-labelledby="home-waiting" class="flex flex-col gap-4">
			<div class="flex flex-wrap items-end justify-between gap-3">
				<div class="flex flex-col gap-1">
					<h2 id="home-waiting" class="text-2xl font-semibold tracking-tight sm:text-3xl">
						Waiting for you
					</h2>
					<p class="text-sm text-muted-fg">{waitingLine(libs)}</p>
				</div>
				<div class="flex items-center gap-4">
					<a
						href={resolve('review')}
						class="inline-flex min-h-10 items-center gap-1.5 text-sm font-medium text-accent underline-offset-4 hover:underline"
					>
						All proposals <span aria-hidden="true">→</span>
					</a>
				</div>
			</div>
			{#if proposals.length}
				<div class="grid gap-4 md:grid-cols-2 sm:gap-5">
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
				<h2 id="home-libraries" class="text-2xl font-semibold tracking-tight sm:text-3xl">
					Your libraries
				</h2>
				{#if libs.length}<p class="text-sm text-muted-fg">{librariesLine(libs)}</p>{/if}
			</div>
			{#if admin}
				<a
					href={resolve('settings/libraries')}
					class="inline-flex min-h-10 items-center gap-1.5 text-sm font-medium text-accent underline-offset-4 hover:underline"
				>
					Manage in Settings <span aria-hidden="true">→</span>
				</a>
			{/if}
		</div>
		{#if libs.length}
			<LibraryTable {libs} {admin} {now} onchanged={() => void reload()} />
		{:else}
			<EmptyState title="No libraries yet">
				<a href={resolve('settings/servers')} class="underline">Connect a Plex server</a> to sync its
				libraries.
			</EmptyState>
		{/if}
	</section>
</div>
