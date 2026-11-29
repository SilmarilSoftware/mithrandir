import type { components } from '$lib/api/schema';
import { relativeTime } from '$lib/time';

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
export const suggestions = [
	'Something silent and funny',
	'A thriller for tonight',
	'Films under 90 minutes',
	'What is missing a collection?'
];

export type Badge = { label: string; tone: 'good' | 'working' | 'problem' | 'idle' };

/** A library card's overall state. */
export function libraryBadge(lib: HomeLibrary): Badge {
	if ((lib.jobs ?? []).length) return { label: 'Working', tone: 'working' };
	if (lib.lastCategorize?.status === 'failed' || lib.index.state === 'failed')
		return { label: 'Problem', tone: 'problem' };
	if (lib.syncState === 'never') return { label: 'Not synced yet', tone: 'idle' };
	return { label: 'All good', tone: 'good' };
}

/** How much of the library chat can search: "21 of 21". */
export function readyForChat(lib: HomeLibrary): string {
	const { state, itemsEmbedded, itemsTotal } = lib.index;
	if (state === 'failed') return 'Failed';
	if (state === 'none') return 'Not yet';
	return `${itemsEmbedded} of ${itemsTotal}`;
}

const jobNames: Record<string, string> = {
	'plex.sync': 'Syncing',
	'index.library': 'Getting films ready for chat',
	'proposals.categorize': 'Auto-categorizing'
};

/**
 * What a running job on a library card says: "Auto-categorizing · 3 of 8".
 * A job Mithrandir queued on its own says so: a sync the schedule queued
 * runs "automatically", and a categorization a sync queued runs "after sync".
 */
export function jobLine(job: Job): string {
	let name = jobNames[job.type] ?? 'Working';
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

/** "Collection · director" for a proposal card. */
export function proposalKind(target: string, type: string): string {
	const t = target.charAt(0).toUpperCase() + target.slice(1);
	return type ? `${t} · ${type}` : t;
}
