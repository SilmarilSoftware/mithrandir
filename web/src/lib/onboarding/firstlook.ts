import type { components } from '$lib/api/schema';

type HomeLibrary = components['schemas']['HomeLibrary'];
type Job = components['schemas']['Job'];

export type LookState = 'waiting' | 'working' | 'done' | 'failed';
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
// auto-categorize run, which the last setup step follows.
export function firstLookLines(l: HomeLibrary, admin: boolean): LookLine[] {
	const lines: LookLine[] = [syncLine(l), indexLine(l)];
	if (admin) lines.push(categorizeLine(l));
	return lines;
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

function categorizeLine(l: HomeLibrary): LookLine {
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
	return { label, state: 'waiting', text: 'Starts after the search index' };
}
