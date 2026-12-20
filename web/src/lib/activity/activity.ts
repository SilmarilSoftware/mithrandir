import type { components } from '#lib/api/schema.js';
import { countOf, nouns, type Nouns } from '#lib/library/nouns.ts';
import { relativeTime } from '#lib/time.ts';

// How the Activity page words each change Mithrandir made, as plain
// functions over the entries the API lists. mediaType is the entry's
// library's, for its words: movies or shows.

export type ActivityEntry = components['schemas']['ActivityEntry'];
type Film = components['schemas']['ActivityFilm'];

/**
 * A piece of an entry's sentence: plain words, a film, or the collection or
 * playlist (a link while Mithrandir still manages it).
 */
export type Part = { text: string; role?: 'film' | 'output' };

/** Which mark an entry shows: films in, films out, both, or another change. */
export type Mark = 'add' | 'remove' | 'change' | 'sync' | 'delete' | 'rule';

/** "the collection" or "the playlist". */
const noun = (e: ActivityEntry) => `the ${e.target}`;

const why: Record<NonNullable<ActivityEntry['reason']>, string> = {
	drifted: 'someone changed it in Plex',
	missing: 'the last sync did not find it in Plex',
	lost_access: 'Plex no longer reports you as the server owner'
};

const named = (list: Film[] | null) => list ?? [];

/** The films one change added, or removed, as a phrase: one by name, else a count. */
function what(list: Film[] | null, count: number, mediaType?: string): Part {
	const one = named(list);
	return count === 1 && one.length === 1
		? { text: one[0].title, role: 'film' }
		: { text: countOf(count, mediaType) };
}

/** The sentence that says what happened, in the person's terms. */
export function sentence(e: ActivityEntry, mediaType?: string): Part[] {
	const out: Part = { text: e.title, role: 'output' };
	const w: Nouns = nouns(mediaType);
	switch (e.kind) {
		case 'created':
			return [{ text: `Added ${noun(e)} ` }, out, { text: ' to Plex' }];
		case 'auto_added':
			return [what(e.addedFilms, e.added, mediaType), { text: ' joined ' }, out];
		case 'added':
		case 'edited':
			if (e.added && e.removed) return [{ text: `Changed the ${w.many} in ` }, out];
			if (e.removed)
				return [
					{ text: 'Took ' },
					what(e.removedFilms, e.removed, mediaType),
					{ text: ' out of ' },
					out
				];
			return [{ text: 'Added ' }, what(e.addedFilms, e.added, mediaType), { text: ' to ' }, out];
		case 'synced_to_plex':
			return [{ text: 'Synced ' }, out, { text: ' to Plex' }];
		case 'synced_from_plex':
			return [{ text: 'Synced ' }, out, { text: ' from Plex' }];
		case 'adopted':
			return [{ text: `Started managing ${noun(e)} ` }, out];
		case 'deleted':
			return [{ text: `Deleted ${noun(e)} ` }, out, { text: ' from Plex' }];
		case 'auto_apply_on':
			return [{ text: `Started adding new ${w.many} that fit to ` }, out];
		case 'auto_apply_off': {
			const parts: Part[] = [{ text: `Stopped adding new ${w.many} to ` }, out];
			if (e.automatic && e.reason) parts.push({ text: ` because ${why[e.reason]}` });
			return parts;
		}
	}
}

/** The mark beside an entry. */
export function mark(e: ActivityEntry): Mark {
	switch (e.kind) {
		case 'synced_to_plex':
		case 'synced_from_plex':
			return 'sync';
		case 'deleted':
			return 'delete';
		case 'auto_apply_on':
		case 'auto_apply_off':
			return 'rule';
		case 'adopted':
			return 'add';
	}
	if (e.added && e.removed) return 'change';
	return e.removed ? 'remove' : 'add';
}

/** "Elf, Up, The Grinch and 9 more": up to `shown` names, then a count. */
export function filmNames(list: Film[] | null, count: number, shown = 3): string {
	const names = named(list)
		.slice(0, shown)
		.map((f) => f.title);
	const more = count - names.length;
	if (!names.length) return '';
	if (more > 0) return `${names.join(', ')} and ${more} more`;
	if (names.length === 1) return names[0];
	return `${names.slice(0, -1).join(', ')} and ${names.at(-1)}`;
}

/**
 * The lines under the sentence that name the films, each with its sign. A
 * line says what its films are only when that is not plain from the
 * sentence. None when the sentence already names the only film.
 */
export function filmLines(e: ActivityEntry): { sign: '+' | '−'; label: string; text: string }[] {
	if (e.kind === 'adopted' || sentence(e).some((p) => p.role === 'film')) return [];
	const both = e.added > 0 && e.removed > 0;
	const [put, took] =
		e.kind === 'synced_to_plex'
			? ['Put back in Plex', 'Taken out of Plex']
			: e.kind === 'synced_from_plex'
				? ['Now in Plex', 'No longer in Plex']
				: both
					? ['Added', 'Removed']
					: ['', ''];
	const lines: { sign: '+' | '−'; label: string; text: string }[] = [];
	const added = filmNames(e.addedFilms, e.added);
	const removed = filmNames(e.removedFilms, e.removed);
	if (added) lines.push({ sign: '+', label: put, text: added });
	if (removed) lines.push({ sign: '−', label: took, text: removed });
	return lines;
}

/** The quiet words before the time: who did it, and the item count of an adoption. */
export function note(e: ActivityEntry, mediaType?: string): string {
	return [
		e.automatic ? 'Automatic' : '',
		e.kind === 'adopted' ? countOf(e.added, mediaType) : '',
		e.undone ? 'Undone' : ''
	]
		.filter(Boolean)
		.join(' · ');
}

const sameDay = (a: Date, b: Date) =>
	a.getFullYear() === b.getFullYear() &&
	a.getMonth() === b.getMonth() &&
	a.getDate() === b.getDate();

/** A day's heading, in the browser's time zone: "Today", "Yesterday", "Fri, Dec 12". */
export function dayLabel(at: Date, now: Date): string {
	if (sameDay(at, now)) return 'Today';
	const yesterday = new Date(now);
	yesterday.setDate(now.getDate() - 1);
	if (sameDay(at, yesterday)) return 'Yesterday';
	return new Intl.DateTimeFormat('en-US', {
		weekday: 'short',
		month: 'short',
		day: 'numeric',
		year: at.getFullYear() === now.getFullYear() ? undefined : 'numeric'
	}).format(at);
}

/**
 * When a change happened, under its day's heading: "10 minutes ago" today,
 * else the time of day ("10:42 PM"), since the heading already names the day.
 */
export function timeOfChange(at: Date, now: Date): string {
	if (sameDay(at, now)) return relativeTime(at, now);
	return new Intl.DateTimeFormat('en-US', { timeStyle: 'short' }).format(at);
}

/** The entries, newest first, under a heading for each day. */
export function byDay(
	entries: ActivityEntry[],
	now: Date
): { label: string; entries: ActivityEntry[] }[] {
	const days: { label: string; entries: ActivityEntry[] }[] = [];
	for (const e of entries) {
		const label = dayLabel(new Date(e.at), now);
		const day = days.at(-1);
		if (day?.label === label) day.entries.push(e);
		else days.push({ label, entries: [e] });
	}
	return days;
}
