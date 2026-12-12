import type { components } from '#lib/api/schema.js';
import { savedSteps, type Step } from './steps';

type Message = components['schemas']['ChatMessageJSON'];

/**
 * A saved exchange: the user's message and what Mithrandir did about it. The
 * assistant's tool calls fold into steps, its words into replies, and tool
 * results stay out of view.
 */
export type ChatTurn = {
	/** The user message, or null for messages before the first one. */
	user: Message | null;
	steps: Step[];
	replies: Message[];
	/** Every message of the turn, to place the drafts it made. */
	messageIds: string[];
};

/** Splits saved messages into turns, one per user message. */
export function groupTurns(messages: Message[]): ChatTurn[] {
	const groups: Message[][] = [];
	for (const m of messages) {
		if (m.role === 'user' || !groups.length) groups.push([m]);
		else groups.at(-1)!.push(m);
	}
	return groups.map((g) => {
		const user = g[0].role === 'user' ? g[0] : null;
		const rest = user ? g.slice(1) : g;
		return {
			user,
			steps: savedSteps(rest),
			replies: rest.filter((m) => m.role === 'assistant' && m.text.trim()),
			messageIds: g.map((m) => m.id)
		};
	});
}
