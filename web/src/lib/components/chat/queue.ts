import type { components } from '#lib/api/schema.js';

type Problem = components['schemas']['ErrorModel'];

/** A message waiting to go to its chat while a reply runs, or one the server refused. */
export type Queued = {
	id: number;
	conversationId: string;
	/** The message as it is sent, each mention written by its ID. */
	text: string;
	/** On its way to the server. */
	sending: boolean;
	/**
	 * Set once the server refused it, to why: '' when a pop-up already said
	 * so. A refused message stays until it is edited or removed.
	 */
	error?: string;
};

/**
 * The waiting messages that go next, together as one message: every one of
 * the chat first in line, in order, or with `single` only the first.
 * Refused ones and ones already on their way are left out.
 */
export function nextBatch(queue: Queued[], single = false): Queued[] {
	const open = queue.filter((q) => !q.sending && q.error === undefined);
	const batch = open.filter((q) => q.conversationId === open[0].conversationId);
	return single ? batch.slice(0, 1) : batch;
}

/**
 * The job of the running reply that a refused send names, or '' when the
 * refusal is of another kind, such as no chat model.
 */
export function busyJob(error: unknown): string {
	const details = (error as Problem | null | undefined)?.errors ?? [];
	const job = details.find((d) => d.location === 'job')?.value;
	return typeof job === 'string' ? job : '';
}
