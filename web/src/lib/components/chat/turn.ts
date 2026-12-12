import type { ChatEvent } from '#lib/events.ts';

/**
 * A tool call the running turn made, as the stream reported it: its
 * arguments in short when it started, its result in short when it finished.
 */
export type ToolLine = { tool: string; input: string; summary: string; done: boolean };

/** What the page shows of a chat turn while it runs. */
export type Turn = {
	messageId: string;
	text: string;
	tools: ToolLine[];
	error: string;
	done: boolean;
};

export const newTurn = (messageId: string): Turn => ({
	messageId,
	text: '',
	tools: [],
	error: '',
	done: false
});

/**
 * Folds one chat event into the turn it belongs to. An event for another
 * user message starts a fresh turn, since events can arrive before the send
 * call answers. Title and draft events leave the turn as it is.
 */
export function applyChat(turn: Turn | null, e: ChatEvent): Turn {
	const t = turn && turn.messageId === e.messageId ? turn : newTurn(e.messageId);
	switch (e.kind) {
		case 'token':
			return { ...t, text: t.text + (e.text ?? '') };
		case 'tool_started':
			return {
				...t,
				tools: [
					...t.tools,
					{ tool: e.tool ?? '', input: e.summary ?? '', summary: '', done: false }
				]
			};
		case 'tool_finished': {
			const i = t.tools.findLastIndex((l) => l.tool === e.tool && !l.done);
			const line = {
				tool: e.tool ?? '',
				input: t.tools[i]?.input ?? '',
				summary: e.summary ?? '',
				done: true
			};
			const tools = i < 0 ? [...t.tools, line] : t.tools.with(i, line);
			return { ...t, tools };
		}
		case 'finished':
			return { ...t, done: true };
		case 'failed':
			return { ...t, done: true, error: e.error || 'The reply failed.' };
		default:
			return t;
	}
}
