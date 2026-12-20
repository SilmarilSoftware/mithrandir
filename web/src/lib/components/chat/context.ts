import type { components } from '#lib/api/schema.js';
import { counted } from '#lib/library/nouns.ts';

// How a chat's next message fills the chat model's context window, as the
// conversation's detail reports it (chatContextJSON), turned into what the
// gauge under the chat box shows. Token counts are estimates; only admins see them.

export type ChatContext = components['schemas']['ChatContextJSON'];

export type ContextRow = {
	tone: 'instructions' | 'words' | 'tools' | 'free' | 'reserved';
	label: string;
	detail?: string;
	tokens: number;
	/** Percent of the room for instructions and earlier messages; none for what is kept back. */
	share?: number;
};

/** The gauge turns coral from here. */
export const hotAt = 80;

/** Turns that gave up detail to make room, of every kind. */
export function trimmed(c: ChatContext): number {
	return c.titles + c.wordsOnly + c.dropped;
}

/**
 * The breakdown, in the bar's order: the room for the instructions and
 * earlier messages (what is used, then what is free), then the rest of the
 * window, kept for the next message's searches and the reply.
 */
export function contextRows(c: ChatContext): ContextRow[] {
	const room = c.instructions + c.room;
	const free = Math.max(0, room - c.instructions - c.words - c.tools);
	const share = (n: number) => (room > 0 ? Math.round((n * 100) / room) : 0);
	return [
		{
			tone: 'instructions',
			label: 'Instructions and tools',
			detail: 'Sent with every message',
			tokens: c.instructions,
			share: share(c.instructions)
		},
		{ tone: 'words', label: 'Your messages and replies', tokens: c.words, share: share(c.words) },
		{
			tone: 'tools',
			label: 'Search results',
			detail: c.titles
				? `${counted(c.titles, 'older search', 'older searches')} cut to titles`
				: 'Details from its searches',
			tokens: c.tools,
			share: share(c.tools)
		},
		{ tone: 'free', label: 'Free', tokens: free, share: share(free) },
		{
			tone: 'reserved',
			label: 'Kept for the next reply',
			detail: 'Its searches and answer',
			tokens: c.reserved
		}
	];
}

/**
 * What a full chat has given up, in one sentence, or '' when nothing has.
 * many is the library's word for its items, such as movies.
 */
export function trimNote(c: ChatContext, many: string): string {
	if (!trimmed(c)) return '';
	const parts: string[] = [];
	if (c.titles) {
		parts.push(
			c.titles === 1
				? '1 older search keeps only its titles'
				: `${c.titles} older searches keep only their titles`
		);
	}
	if (c.wordsOnly) {
		parts.push(
			`${counted(c.wordsOnly, 'older turn', 'older turns')} keep${c.wordsOnly === 1 ? 's' : ''} only what was said`
		);
	}
	if (c.dropped) {
		parts.push(
			c.dropped === 1 ? 'the oldest turn is left out' : `the ${c.dropped} oldest turns are left out`
		);
	}
	const list = parts.length > 1 ? `${parts.slice(0, -1).join(', ')} and ${parts.at(-1)}` : parts[0];
	const still =
		c.titles && !c.wordsOnly && !c.dropped
			? ` Mithrandir still knows which ${many} it showed you, but not their details.`
			: '';
	return `This chat is full, so to make room ${list}.${still}`;
}

/** The quiet line in the chat after the newest turn that gave up detail. */
export function trimLine(c: ChatContext): string {
	return c.wordsOnly || c.dropped
		? 'Mithrandir keeps less of the chat above, to make room'
		: 'Searches above now keep only their titles, to make room';
}
