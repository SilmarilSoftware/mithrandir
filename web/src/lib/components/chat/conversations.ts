import type { components } from '$lib/api/schema';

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

const nouns: Record<string, [string, string]> = {
	movie: ['film', 'films'],
	show: ['show', 'shows']
};

/** A library's size in its own words: "21 films", "1 show". */
export function librarySize(library: Pick<Library, 'itemCount' | 'mediaType'>): string {
	const [one, many] = nouns[library.mediaType] ?? ['item', 'items'];
	return `${library.itemCount} ${library.itemCount === 1 ? one : many}`;
}

/** A library and its size for a chat header: "Movies · 21 films". */
export function libraryLine(library: Pick<Library, 'title' | 'itemCount' | 'mediaType'>): string {
	return `${library.title} · ${librarySize(library)}`;
}
