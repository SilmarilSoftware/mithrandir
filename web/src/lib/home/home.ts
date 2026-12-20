import type { components } from '#lib/api/schema.js';
import { nouns } from '#lib/library/nouns.ts';
import { relativeTime } from '#lib/time.ts';

// The words on Home, as plain functions over the home summary, so the page
// components only lay them out.

export type HomeLibrary = components['schemas']['HomeLibrary'];
export type Job = components['schemas']['Job'];

/** "Good evening, Mike." by the hour of `now`. */
export function greeting(now: Date, name: string): string {
	const h = now.getHours();
	const part = h < 5 ? 'evening' : h < 12 ? 'morning' : h < 18 ? 'afternoon' : 'evening';
	return name ? `Good ${part}, ${name}.` : `Good ${part}.`;
}

/** Ideas for the ask box; picking one fills it in. */
export const suggestions = (mediaType?: string) =>
	mediaType === 'show'
		? [
				'A show for tonight',
				'Short comedy series',
				'Sci-fi from the 90s',
				'Which shows need a collection?'
			]
		: [
				'Something silent and funny',
				'A thriller for tonight',
				'Movies under 90 minutes',
				'What is missing a collection?'
			];

const syncJob = 'plex.sync';

/** The libraries that are on from one Plex server, and its running sync. */
export type ServerGroup = {
	connectionId: string;
	name: string;
	libraries: HomeLibrary[];
	/** The server's sync while it is queued or running: one for all its libraries. */
	sync?: Job;
};

/**
 * The libraries that are on, grouped by server in the order servers first
 * appear. A sync covers every library of a server, so the home summary
 * repeats it on each; here it belongs to the server.
 */
export function serverGroups(libs: HomeLibrary[]): ServerGroup[] {
	const groups: ServerGroup[] = [];
	for (const l of libs.filter((l) => l.enabled)) {
		let g = groups.find((g) => g.connectionId === l.connectionId);
		if (!g) groups.push((g = { connectionId: l.connectionId, name: l.serverName, libraries: [] }));
		g.libraries.push(l);
		g.sync ??= l.jobs?.find((j) => j.type === syncJob);
	}
	return groups;
}

/** A library's own queued or running jobs, leaving out its server's sync. */
export const libraryJobs = (lib: HomeLibrary): Job[] =>
	(lib.jobs ?? []).filter((j) => j.type !== syncJob);

/** A server's line: "Synced 2 minutes ago · next sync in 4 hours". */
export function serverLine(group: ServerGroup, now: Date): string {
	const last = group.libraries
		.map((l) => l.syncedAt)
		.filter((at): at is string => !!at)
		.sort()
		.at(-1);
	const auto = group.libraries.some((l) => l.syncedAutomatically);
	const synced = last
		? `${auto ? 'Synced automatically' : 'Synced'} ${relativeTime(new Date(last), now)}`
		: 'Not synced yet';
	const next = group.sync ? '' : nextSyncLine(group.libraries[0], now);
	return next ? `${synced} · ${next.charAt(0).toLowerCase()}${next.slice(1)}` : synced;
}

/** "3 libraries organized on 2 servers · 10 not organized yet". */
export function librariesLine(libs: HomeLibrary[]): string {
	const on = libs.filter((l) => l.enabled);
	const off = libs.length - on.length;
	const servers = new Set(on.map((l) => l.connectionId)).size;
	const organized = on.length
		? `${on.length} ${on.length === 1 ? 'library' : 'libraries'} organized${servers > 1 ? ` on ${servers} servers` : ''}`
		: '';
	return [organized, off ? `${off} not organized yet` : ''].filter(Boolean).join(' · ');
}

/** How much of the library chat can search: "21 of 21". */
export function readyForChat(lib: HomeLibrary): string {
	const { state, itemsEmbedded, itemsTotal } = lib.index;
	if (state === 'failed') return 'Failed';
	if (state === 'none') return 'Not yet';
	return `${itemsEmbedded} of ${itemsTotal}`;
}

const jobNames: Record<string, (many: string) => string> = {
	'plex.sync': () => 'Syncing',
	'index.library': (many) => `Getting ${many} ready for chat`,
	'proposals.categorize': () => 'Auto-categorizing'
};

/**
 * What a running job on a library card says: "Auto-categorizing · 3 of 8".
 * A job Mithrandir queued on its own says so: a sync the schedule queued
 * runs "automatically", and a categorization a sync queued runs "after sync".
 * mediaType is the library's, for its words: movies or shows.
 */
export function jobLine(job: Job, mediaType?: string): string {
	let name = jobNames[job.type]?.(nouns(mediaType).many) ?? 'Working';
	if (job.trigger === 'schedule')
		name += job.type === 'proposals.categorize' ? ' after sync' : ' automatically';
	if (job.status === 'queued') return `${name} · waiting to start`;
	return job.progressTotal > 0 ? `${name} · ${job.progressDone} of ${job.progressTotal}` : name;
}

/**
 * When the sync schedule next syncs the library: "Next sync in 4 hours", or
 * "Next sync soon" once that time has passed. Empty when the schedule is off.
 */
export function nextSyncLine(lib: HomeLibrary, now: Date): string {
	if (!lib.nextSyncAt) return '';
	const at = new Date(lib.nextSyncAt);
	if (Number.isNaN(at.getTime())) return '';
	return at.getTime() - now.getTime() < 60_000
		? 'Next sync soon'
		: `Next sync ${relativeTime(at, now)}`;
}

/** Whether a categorization of the library is queued or running. */
export const categorizing = (lib: HomeLibrary | undefined) =>
	!!lib?.jobs?.some((j) => j.type === 'proposals.categorize');

/**
 * The line under "Waiting for you": how many proposals wait and where, from
 * every library on Home.
 */
export function waitingLine(libs: HomeLibrary[]): string {
	const n = libs.reduce((sum, l) => sum + l.stagedProposals, 0);
	const holding = libs.filter((l) => l.stagedProposals > 0);
	const proposals = `${n} ${n === 1 ? 'proposal' : 'proposals'} waiting`;
	const count =
		n === 0
			? libs.length === 1
				? `Nothing waiting in ${libs[0].title}`
				: 'Nothing waiting'
			: holding.length === 1
				? `${proposals} in ${holding[0].title}`
				: `${proposals} across ${holding.length} libraries`;
	return libs.some(categorizing) ? `${count} · auto-categorize is running` : count;
}

/**
 * "Collection · director" for a proposal card. A TV library's studios are
 * its networks, so a show's studio group reads "network".
 */
export function proposalKind(target: string, type: string, mediaType = 'movie'): string {
	const t = target.charAt(0).toUpperCase() + target.slice(1);
	const named = type === 'studio' && mediaType === 'show' ? 'network' : type;
	return named ? `${t} · ${named}` : t;
}
