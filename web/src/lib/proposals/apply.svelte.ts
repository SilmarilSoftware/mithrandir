import { api, problemDetail } from '#lib/api/client.ts';
import { toast } from '#lib/components/ui/toast.svelte.ts';
import { subscribeJobs, type Job } from '#lib/events.ts';
import type { ProposalEditor } from './editor.svelte';

export const applyJobType = 'output.apply';

/** How an apply ended, read from the proposal once its job is over. */
export type ApplyOutcome = 'applied' | 'uncertain' | 'failed';

const finished = (job: Job) => job.status === 'succeeded' || job.status === 'failed';

/**
 * Adds one collection or playlist proposal to Plex (approving it first if it
 * is still staged) and follows its apply job over the event stream until it ends. The proposal itself is the source of truth:
 * when the job ends the editor reloads it, and its state says how it went.
 */
export class ApplyTracker {
	phase = $state<'idle' | 'starting' | 'running'>('idle');
	job = $state<Job>();
	outcome = $state<ApplyOutcome>();
	error = $state<string>();

	private stop: (() => void) | undefined;
	// Events that arrive while the apply request is in flight, by job ID, so
	// a job that finishes before the request answers is not missed.
	private early: Record<string, Job> = {};
	// The stream subscribed while the apply request was in flight. A job
	// that ended before then sent its events to nobody, so check once the
	// request answers.
	private readyEarly = false;
	private finishing = false;

	constructor(private editor: ProposalEditor) {
		// An apply already under way when the page opened: follow it.
		const state = editor.proposal.state;
		if (state === 'applying' || state === 'apply_pending') this.follow();
	}

	get active(): boolean {
		return this.phase !== 'idle';
	}

	async start(): Promise<void> {
		if (this.active || this.editor.busy) return;
		this.phase = 'starting';
		this.outcome = this.error = this.job = undefined;
		this.early = {};
		this.readyEarly = false;
		this.listen();
		const { data, error } = await api.POST('/api/v1/proposals/{id}/add-to-plex', {
			params: { path: { id: this.editor.proposal.id } }
		});
		if (!data) {
			toast(problemDetail(error, 'Could not add it to Plex.'), 'danger');
			this.close();
			await this.editor.reload();
			return;
		}
		this.phase = 'running';
		const job = this.early[data.job.id] ?? data.job;
		this.early = {};
		this.track(job);
		if (this.readyEarly && !finished(job)) void this.check();
	}

	/** Closes the event stream; for use as an $effect cleanup. */
	close(): void {
		this.stop?.();
		this.stop = undefined;
		this.phase = 'idle';
	}

	private follow() {
		this.phase = 'running';
		this.listen();
	}

	private listen() {
		this.stop?.();
		this.stop = subscribeJobs(
			(job) => this.onjob(job),
			// The stream holds no history: after a (re)connect, check whether
			// the apply ended while nobody was listening.
			() => this.onready()
		);
	}

	private onready() {
		if (this.phase === 'starting') this.readyEarly = true;
		else void this.check();
	}

	private onjob(job: Job) {
		if (job.type !== applyJobType) return;
		if (this.phase === 'starting') this.early[job.id] = job;
		else if (this.phase !== 'running') return;
		else if (this.job?.id === job.id) this.track(job);
		// Following an apply started elsewhere: its job ID is unknown and a
		// job names no proposal, so any apply that ends only prompts a check.
		else if (!this.job && finished(job)) void this.check();
	}

	private track(job: Job) {
		this.job = job;
		if (finished(job)) void this.finish();
	}

	private async check() {
		if (this.phase !== 'running') return;
		await this.editor.reload();
		const state = this.editor.proposal.state;
		if (state === 'applied' || state === 'apply_uncertain') await this.finish(false);
	}

	private async finish(reload = true) {
		if (this.phase !== 'running' || this.finishing) return;
		this.finishing = true;
		const job = this.job;
		this.stop?.();
		this.stop = undefined;
		if (reload) await this.editor.reload();
		this.finishing = false;
		this.phase = 'idle';
		const state = this.editor.proposal.state;
		if (state === 'applied') {
			this.outcome = 'applied';
			toast('Added to Plex.', 'success');
		} else if (state === 'apply_uncertain') {
			this.outcome = 'uncertain';
			this.error = job?.error;
		} else if (job?.status === 'succeeded') {
			// The write went through but the proposal did not read back as
			// applied, so do not call it a failure.
			toast('Added to Plex. Reload the page to see it.', 'success');
		} else {
			this.outcome = 'failed';
			this.error = job?.error;
		}
	}
}
