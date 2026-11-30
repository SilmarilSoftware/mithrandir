import type { components } from '$lib/api/schema';

type HomeLibrary = components['schemas']['HomeLibrary'];
type Job = components['schemas']['Job'];
type Estimate = components['schemas']['CategorizeEstimate'];

/** optional: the step is the person's to take or skip, such as auto-categorize. */
export type LookState = 'waiting' | 'working' | 'done' | 'failed' | 'optional';
/** One job of a library's first look: what it is, how it went, in words. */
export type LookLine = { label: string; state: LookState; text: string };

const active = (l: HomeLibrary, type: string): Job | undefined =>
	(l.jobs ?? []).find((j) => j.type === type);

const progress = (job: Job, what: string): string =>
	job.status === 'queued'
		? 'Waiting to start'
		: job.progressTotal > 0
			? `${what}: ${job.progressDone} of ${job.progressTotal}`
			: `${what}…`;

// firstLookLines words a library's sync, search index and, for an admin, its
// auto-categorize run, which the last setup step follows. Nothing
// categorizes on its own: once the library is ready, setup asks, and
// skipped is whether the admin said Not now.
export function firstLookLines(l: HomeLibrary, admin: boolean, skipped = false): LookLine[] {
	const lines: LookLine[] = [syncLine(l), indexLine(l)];
	if (admin) lines.push(categorizeLine(l, skipped));
	return lines;
}

// readyToAsk reports whether setup asks the admin to auto-categorize the
// library: it synced, its search index is done, and it never ran.
export const readyToAsk = (l: HomeLibrary): boolean =>
	l.syncedAt !== null && !(l.jobs ?? []).length && !l.lastCategorize;

// costLine says in one line what the next run would cost on a priced cloud
// model, from the run estimate, or '' when the model has no price, such as
// a local one.
export function costLine(e: Estimate | undefined): string {
	if (!e || e.costLow == null || e.costHigh == null) return '';
	const cost =
		e.costHigh < 0.01
			? 'under $0.01'
			: `up to about ${e.costHigh.toLocaleString('en-US', { style: 'currency', currency: 'USD' })}`;
	return `Your categorize model is a paid cloud model: a run costs ${cost}.`;
}

function syncLine(l: HomeLibrary): LookLine {
	const label = 'Sync';
	const job = active(l, 'plex.sync');
	if (job) return { label, state: 'working', text: progress(job, 'Reading movies') };
	if (l.syncedAt) return { label, state: 'done', text: `${l.itemCount} movies` };
	return { label, state: 'waiting', text: 'Not synced yet' };
}

function indexLine(l: HomeLibrary): LookLine {
	const label = 'Search index';
	const job = active(l, 'index.library');
	if (job) return { label, state: 'working', text: progress(job, 'Indexing films') };
	const { state, itemsEmbedded, itemsTotal } = l.index;
	if (state === 'ready')
		return { label, state: 'done', text: `${itemsEmbedded} of ${itemsTotal} films ready for chat` };
	if (state === 'failed')
		return { label, state: 'failed', text: 'Indexing stopped; it continues after the next sync' };
	if (state === 'building') return { label, state: 'working', text: 'Indexing films…' };
	return { label, state: 'waiting', text: 'Starts after the sync' };
}

function categorizeLine(l: HomeLibrary, skipped: boolean): LookLine {
	const label = 'Auto-categorize';
	const job = active(l, 'proposals.categorize');
	if (job)
		return {
			label,
			state: 'working',
			text: job.status === 'queued' ? 'Waiting to start' : 'Looking for groups…'
		};
	const last = l.lastCategorize;
	if (last?.status === 'failed') return { label, state: 'failed', text: 'The last run failed' };
	if (last) {
		const n = l.stagedProposals;
		return {
			label,
			state: 'done',
			text: n === 1 ? '1 proposal waiting for review' : `${n} proposals waiting for review`
		};
	}
	if (!readyToAsk(l))
		return { label, state: 'waiting', text: 'Asks once the search index is ready' };
	return {
		label,
		state: 'optional',
		text: skipped ? 'Skipped for now' : 'Ready to look for collections'
	};
}
