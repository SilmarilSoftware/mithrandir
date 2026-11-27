import type { components } from '$lib/api/schema';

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

/**
 * Listens to the event stream for a job the caller is about to start. The
 * stream holds no history, so the caller waits for `ready` before starting
 * the job: a job that ends before the stream connects would otherwise end
 * unseen.
 */
export function connectJobs(onjob: (job: Job) => void): { stop: () => void; ready: Promise<void> } {
	let connected = () => {};
	const ready = new Promise<void>((resolve) => (connected = resolve));
	return { stop: subscribeJobs(onjob, () => connected()), ready };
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
