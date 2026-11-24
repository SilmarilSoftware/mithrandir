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
