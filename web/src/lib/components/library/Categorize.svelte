<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { subscribeJobs, type Job } from '#lib/events.ts';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';
	import Progress from '../ui/Progress.svelte';

	type Status = components['schemas']['CategorizeStatusOutputBody'];

	let { libraryId }: { libraryId: string } = $props();

	let status = $state<Status | null>(null);
	let failure = $state('');
	let finished = $state<Job | null>(null);
	let starting = $state(false);
	// The job this card last saw running, so its end is reported even when a
	// reload already shows no job.
	let followed = '';

	// Only the newest load lands, so a slow answer never overwrites a newer one.
	let loads = 0;
	async function load() {
		const n = ++loads;
		const { data, error } = await api.GET('/api/v1/libraries/{id}/categorize', {
			params: { path: { id: libraryId } }
		});
		if (n !== loads) return;
		if (data) {
			[status, failure] = [data, ''];
			if (data.job) followed = data.job.id;
		} else failure = problemDetail(error, 'Could not load auto-categorization.');
	}

	async function run() {
		starting = true;
		finished = null;
		const { data, error } = await api.POST('/api/v1/libraries/{id}/categorize', {
			params: { path: { id: libraryId } }
		});
		starting = false;
		if (!data) {
			failure = problemDetail(error, 'Could not start auto-categorization.');
			return;
		}
		failure = '';
		followed = data.job.id;
		if (status) status = { ...status, job: data.job };
		void load();
	}

	// Any categorize job may be this library's, such as one a sync queued, so
	// each event reloads the counts. The job this card follows reports how it
	// ended.
	function onjob(job: Job) {
		// A recount of the library's groups changes the counts too.
		if (job.type === 'summary.categorize') {
			if (job.status === 'succeeded') void load();
			return;
		}
		if (job.type !== 'proposals.categorize') return;
		if (job.id === followed && (job.status === 'succeeded' || job.status === 'failed')) {
			finished = job;
		}
		void load();
	}

	$effect(() => {
		void load();
		return subscribeJobs(onjob, () => void load());
	});

	const job = $derived(status?.job);
	// Earlier runs judged some groups and others are left: the next run is
	// the next batch.
	const more = $derived(!!status && status.judgedBefore > 0 && status.remaining > 0);
	const reviewHref = $derived(`${resolve('review')}?library=${encodeURIComponent(libraryId)}`);

	const count = (n: number) => n.toLocaleString('en-US');
	const dollars = (n: number) =>
		n < 0.01 ? 'under $0.01' : n.toLocaleString('en-US', { style: 'currency', currency: 'USD' });
	// A rough range for the next run; a local model has no price, so no cost.
	const estimate = $derived.by(() => {
		const e = status?.estimate;
		if (!e) return '';
		const tokens = `about ${count(e.tokensLow)} to ${count(e.tokensHigh)} tokens`;
		const cost =
			e.costLow != null && e.costHigh != null
				? `, ${dollars(e.costLow)} to ${dollars(e.costHigh)}`
				: '';
		return `Next run: ${e.groups} ${e.groups === 1 ? 'group' : 'groups'}, ${tokens}${cost}.`;
	});
	const lastRun = $derived.by(() => {
		const l = status?.lastRun;
		if (!l) return '';
		const cached = l.cacheReadTokens
			? ` ${count(l.cacheReadTokens)} of the tokens in were read from the prompt cache.`
			: '';
		return `Last run: ${count(l.calls)} model ${l.calls === 1 ? 'call' : 'calls'}, ${count(l.inputTokens)} tokens in and ${count(l.outputTokens)} out.${cached}`;
	});
</script>

<Card
	title="Auto-categorize"
	description="Mithrandir finds groups in this library, such as series, directors and studios, asks your categorize model about the strongest ones, and stages the good ones for review. Nothing changes in Plex until you approve and apply."
>
	{#if failure}
		<ErrorState message={failure} onretry={() => void load()} />
	{/if}

	{#if status && !status.available}
		<p class="text-sm text-muted-fg">{status.unavailable}</p>
	{:else if job}
		<div role="status" class="flex flex-col gap-2 text-sm">
			{#if job.status === 'queued'}
				<span>Waiting to start.</span>
			{:else if job.progressTotal > 0}
				<span>
					{job.progressDone} of {job.progressTotal} groups judged · {status?.kept ?? 0} kept
				</span>
				<Progress
					label="Categorization progress"
					value={job.progressDone}
					max={job.progressTotal}
				/>
			{:else}
				<span>Finding groups…</span>
			{/if}
		</div>
	{:else if finished?.status === 'succeeded'}
		<p role="status" class="text-sm">
			Done. New proposals are waiting for your review.
			{#if more}{status?.remaining} more groups are left for another run.{/if}
		</p>
		<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- builds on a resolved path -->
		<a href={reviewHref} class="text-sm underline">Open the review queue</a>
	{:else if finished?.status === 'failed'}
		<ErrorState
			message={`Categorization stopped: ${finished.error || 'unknown error'}. Run it again to continue where it stopped.`}
		/>
	{:else if status && status.judged > 0}
		<p class="text-sm text-muted-fg">
			A run stopped after {status.judged} groups. Running again continues from there.
		</p>
	{:else if more}
		<p class="text-sm text-muted-fg">
			{status?.remaining} more groups have not been judged yet. Run again for the next batch.
		</p>
	{:else if status && status.judgedBefore > 0}
		<p class="text-sm text-muted-fg">
			Every group found in this library has been judged. New titles are picked up after a sync.
		</p>
	{/if}

	{#if !job && (estimate || lastRun)}
		<div class="flex flex-col gap-1 text-sm text-muted-fg">
			{#if estimate}<p>{estimate}</p>{/if}
			{#if lastRun}<p>{lastRun}</p>{/if}
		</div>
	{/if}

	{#snippet footer()}
		<Button onclick={run} disabled={!status?.available || !!job || starting}>
			{more ? 'Find more' : 'Run categorization'}
		</Button>
	{/snippet}
</Card>
