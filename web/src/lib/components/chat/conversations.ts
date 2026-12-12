import type { components } from '#lib/api/schema.js';
import { libraryNames } from '#lib/library/names.ts';

type Conversation = components['schemas']['ConversationInLibrary'];
type Library = components['schemas']['Library'];

export type ConversationGroup = { label: 'Today' | 'Earlier'; conversations: Conversation[] };

/**
 * Splits conversations, already newest first, into Today and Earlier by
 * when each was last updated in the browser's day. Empty groups are dropped.
 */
export function groupConversations(list: Conversation[], now: Date): ConversationGroup[] {
	const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
	const today = list.filter((c) => new Date(c.updatedAt).getTime() >= midnight);
	const earlier = list.filter((c) => new Date(c.updatedAt).getTime() < midnight);
	const groups: ConversationGroup[] = [
		{ label: 'Today', conversations: today },
		{ label: 'Earlier', conversations: earlier }
	];
	return groups.filter((g) => g.conversations.length);
}

/**
 * The library name each conversation's row shows, by conversation id. With
 * one library to chat in and every chat in it, rows get no name; a library
 * the user no longer has gets none rather than its id. With libraries on
 * two or more servers a name says the server too: "Movies · JVision".
 */
export function libraryLabels(
	list: Conversation[],
	libraries: Pick<Library, 'id' | 'title' | 'enabled' | 'serverName'>[]
): Map<string, string> {
	const titles = libraryNames(libraries);
	const used = new Set(libraries.filter((l) => l.enabled).map((l) => l.id));
	for (const c of list) if (titles.has(c.libraryId)) used.add(c.libraryId);
	const labels = new Map<string, string>();
	if (used.size < 2) return labels;
	for (const c of list) {
		const title = titles.get(c.libraryId);
		if (title) labels.set(c.id, title);
	}
	return labels;
}

const nouns: Record<string, [string, string]> = {
	movie: ['film', 'films'],
	show: ['show', 'shows']
};

/** A library's size in its own words: "21 films", "1 show". */
export function librarySize(library: Pick<Library, 'itemCount' | 'mediaType'>): string {
	const [one, many] = nouns[library.mediaType] ?? ['item', 'items'];
	return `${library.itemCount} ${library.itemCount === 1 ? one : many}`;
}

/**
 * A library and its size for a chat header: "Movies · 21 films", or with
 * the name from libraryNames, "Movies · JVision · 21 films".
 */
export function libraryLine(
	library: Pick<Library, 'title' | 'itemCount' | 'mediaType'>,
	name = library.title
): string {
	return `${name} · ${librarySize(library)}`;
}
