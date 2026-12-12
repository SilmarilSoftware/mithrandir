import { api } from '#lib/api/client.ts';
import type { components } from '#lib/api/schema.js';

export type Job = components['schemas']['Job'];

/**
 * Listens to the signed-in user's event stream. `onready` runs on each
 * (re)connect, since the stream holds no history. Returns a function that
 * closes the stream, for use as an $effect cleanup.
 */
export function subscribeJobs(onjob: (job: Job) => void, onready: () => void): () => void {
	const stream = new EventSource('/api/v1/events');
	stream.addEventListener('ready', onready);
	stream.addEventListener('job', (e) => onjob(JSON.parse((e as MessageEvent).data) as Job));
	return () => stream.close();
}

/** How long a page waits for the event stream before giving up on a job. */
export const connectTimeout = 10_000;

/** Says that a job was not started because the event stream never connected. */
export const notConnected = 'Live updates did not connect, so nothing changed. Try again.';

const finished = (job: Job) => job.status === 'succeeded' || job.status === 'failed';

/**
 * Follows one job the caller is about to start, over the event stream. The
 * stream holds no history, so the caller waits for `connect()` before
 * starting the job (a job that ends before the stream listens would end
 * unseen), then hands the job to `follow()`. After the stream reconnects it
 * reads the job back from the API, since events sent while it was down are
 * lost. `onjob` sees each state of that job until `stop()`.
 */
export class JobFollower {
	private close: (() => void) | undefined;
	private connected = () => {};
	private id: string | undefined;
	// Events that arrive before the job's ID is known, by job ID.
	private early: Record<string, Job> = {};
	// The stream reconnected before the job's ID was known.
	private missed = false;
	private ready = false;
	private stopped = false;

	constructor(private onjob: (job: Job) => void) {}

	/** Opens the stream; false, with it closed, if it did not connect within connectTimeout. */
	connect(): Promise<boolean> {
		return new Promise((resolve) => {
			const timer = setTimeout(() => {
				this.stop();
				resolve(false);
			}, connectTimeout);
			this.connected = () => {
				clearTimeout(timer);
				resolve(true);
			};
			this.close = subscribeJobs(
				(job) => this.onevent(job),
				() => this.onready()
			);
		});
	}

	/** Follows the job the start request returned. */
	follow(job: Job): void {
		this.id = job.id;
		const latest = this.early[job.id] ?? job;
		this.early = {};
		this.deliver(latest);
		if (this.missed && !finished(latest)) void this.refresh();
	}

	stop(): void {
		this.stopped = true;
		this.close?.();
		this.close = undefined;
	}

	private onready() {
		if (!this.ready) {
			this.ready = true;
			this.connected();
		} else if (this.id) void this.refresh();
		else this.missed = true;
	}

	private onevent(job: Job) {
		if (!this.id) this.early[job.id] = job;
		else if (job.id === this.id) this.deliver(job);
	}

	private async refresh() {
		const id = this.id!;
		const { data } = await api.GET('/api/v1/jobs/{id}', { params: { path: { id } } });
		if (data && data.job.id === id) this.deliver(data.job);
	}

	private deliver(job: Job) {
		if (!this.stopped) this.onjob(job);
	}
}

export type ChatEvent = components['schemas']['Chat'];

/**
 * Listens for the steps of the user's chat turns, in any conversation.
 * `onready` runs on each (re)connect, since the stream holds no history.
 * `onjob` sees job events too, so a page can notice an index job ending.
 */
export function subscribeChat(
	onchat: (event: ChatEvent) => void,
	onready: () => void,
	onjob: (job: Job) => void = () => {}
): () => void {
	const stream = new EventSource('/api/v1/events');
	stream.addEventListener('ready', onready);
	stream.addEventListener('chat', (e) => onchat(JSON.parse((e as MessageEvent).data) as ChatEvent));
	stream.addEventListener('job', (e) => onjob(JSON.parse((e as MessageEvent).data) as Job));
	return () => stream.close();
}
