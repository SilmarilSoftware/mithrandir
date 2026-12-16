import type { components } from '#lib/api/schema.js';
import { chatsIn, nouns } from '#lib/library/nouns.js';

type HomeLibrary = components['schemas']['HomeLibrary'];
type Server = components['schemas']['Server'];
type Job = components['schemas']['Job'];
type Estimate = components['schemas']['CategorizeEstimate'];

/** How a library's first look is going: still reading, ready, or stopped. */
export type LookState = 'waiting' | 'working' | 'done' | 'failed';

/**
 * Whether the admin can tick a library for collection suggestions:
 * tick (yes), owner (no: only the server's owner can add collections there),
 * or none (no box: a member, or a library that has been looked at already).
 */
export type LookPick = 'tick' | 'owner' | 'none';

/** One library's row in First look. */
export type LookRow = {
	lib: HomeLibrary;
	/** One line on where the library is: syncing, indexing, ready or its suggestions. */
	text: string;
	state: LookState;
	/** A progress bar's done and total while a job counts, else null. */
	bar: { done: number; total: number } | null;
	pick: LookPick;
};

/** A server's libraries in First look, the server's own first. */
export type LookGroup = {
	server: string;
	/** "Your server" or "Shared with you". */
	note: string;
	owned: boolean;
	rows: LookRow[];
};

const active = (l: HomeLibrary, type: string): Job | undefined =>
	(l.jobs ?? []).find((j) => j.type === type);

const n = (x: number) => x.toLocaleString('en-US');

// lookGroups groups the libraries that are on by server, the servers the
// user owns first and then by name, each library worded by lookRow. An
// admin may tick a library on a server they own for suggestions; Plex lets
// only a server's owner add collections, so a shared server's library
// cannot be ticked.
export function lookGroups(libs: HomeLibrary[], servers: Server[], admin: boolean): LookGroup[] {
	const groups = new Map<string, LookGroup>();
	for (const lib of libs) {
		let g = groups.get(lib.connectionId);
		if (!g) {
			const owned = servers.find((s) => s.connectionId === lib.connectionId)?.role !== 'shared';
			g = {
				server: lib.serverName,
				note: owned ? 'Your server' : 'Shared with you',
				owned,
				rows: []
			};
			groups.set(lib.connectionId, g);
		}
		g.rows.push(lookRow(lib, admin, g.owned));
	}
	return [...groups.values()].sort(
		(a, b) => Number(b.owned) - Number(a.owned) || a.server.localeCompare(b.server)
	);
}

// lookRow words one library: its sync, then its search index, then, once
// asked, its suggestions. A library can be ticked while it still syncs or
// indexes; the step's button only works once every library is ready.
export function lookRow(lib: HomeLibrary, admin: boolean, owned: boolean): LookRow {
	const row = (
		text: string,
		state: LookState,
		bar: LookRow['bar'] = null,
		pick: LookPick = 'none'
	): LookRow => ({ lib, text, state, bar, pick });
	const fresh = !lib.lastCategorize && !active(lib, 'proposals.categorize');
	const pick: LookPick = !admin || !fresh ? 'none' : owned ? 'tick' : 'owner';

	const words = nouns(lib.mediaType);
	const sync = active(lib, 'plex.sync');
	if (sync) return row(counting(sync, `Reading ${words.many}`), 'working', bar(sync), pick);
	if (!lib.syncedAt) return row('Not synced yet', 'waiting', null, pick);

	const films = `${n(lib.itemCount)} ${lib.itemCount === 1 ? words.one : words.many}`;
	const index = active(lib, 'index.library');
	if (index) return row(counting(index, 'Indexing for chat'), 'working', bar(index), pick);
	if (lib.index.state === 'building') return row('Indexing for chat…', 'working', null, pick);
	if (lib.index.state === 'failed')
		return row(
			`${films} · indexing stopped; it continues after the next sync`,
			'failed',
			null,
			pick
		);

	const run = active(lib, 'proposals.categorize');
	if (run)
		return row(
			run.status === 'queued' ? 'Waiting to look for collections' : 'Looking for collections…',
			'working'
		);
	if (lib.lastCategorize?.status === 'failed')
		return row(`${films} · looking for collections failed; try again from Home`, 'failed');
	if (lib.lastCategorize) {
		const p = lib.stagedProposals;
		return row(
			`${films} · ${p === 1 ? '1 proposal' : `${n(p)} proposals`} waiting in Review`,
			'done'
		);
	}
	if (lib.index.state === 'ready' && chatsIn(lib.mediaType))
		return row(`${films} · ready for chat`, 'done', null, pick);
	return row(films, 'done', null, pick);
}

const counting = (job: Job, what: string): string =>
	job.status === 'queued'
		? 'Waiting to start'
		: job.progressTotal > 0
			? `${what}: ${n(job.progressDone)} of ${n(job.progressTotal)}`
			: `${what}…`;

const bar = (job: Job): LookRow['bar'] =>
	job.status === 'running' && job.progressTotal > 0
		? { done: job.progressDone, total: job.progressTotal }
		: null;

const dollars = (x: number): string =>
	x < 0.01
		? 'under $0.01'
		: `up to about ${x.toLocaleString('en-US', { style: 'currency', currency: 'USD' })}`;

// costText is what one library's run would cost on a priced cloud model,
// from its estimate, or '' when the model has no price, such as a local one.
export function costText(e: Estimate | undefined): string {
	return e?.costHigh == null || e.costLow == null ? '' : dollars(e.costHigh);
}

// lookFooter words the line beside the step's button: what pressing it
// does with the ticked libraries, and what they cost in all on a priced
// cloud model. None ticked says where to ask later.
export function lookFooter(ticked: (Estimate | undefined)[]): { head: string; note: string } {
	if (!ticked.length)
		return {
			head: 'No suggestions for now.',
			note: 'You can ask for them any time from a library on Home.'
		};
	const word = ticked.length === 1 ? 'library' : 'libraries';
	const priced = ticked.filter((e) => e?.costHigh != null && e.costLow != null);
	const total = priced.reduce((s, e) => s + (e?.costHigh ?? 0), 0);
	const cost = priced.length
		? `Your categorize model is a paid cloud model: ${dollars(total)} in all. `
		: '';
	return {
		head: `Suggestions for ${ticked.length} ${word} will wait for you in Review.`,
		note: `${cost}Nothing changes in Plex until you approve.`
	};
}
