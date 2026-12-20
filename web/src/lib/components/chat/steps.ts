import type { components } from '#lib/api/schema.js';
import { countOf, nouns } from '#lib/library/nouns.ts';
import type { ToolLine } from './turn';

type Message = components['schemas']['ChatMessageJSON'];

/**
 * One tool call of a chat turn, as the page words it: what the model asked
 * for and how many films or shows came back. Saved turns and the running one both
 * become steps, so they read the same.
 */
export type Step = {
	tool: string;
	input: Record<string, unknown>;
	/** Items the call found, when it is a call that finds items. */
	count: number | null;
	failed: boolean;
	done: boolean;
};

// The calls whose result is a number of items worth showing.
const counted = new Set([
	'filter_library',
	'search_library',
	'similar_items',
	'draft_proposal',
	'draft_addition'
]);

const asObject = (v: unknown): Record<string, unknown> => {
	if (typeof v === 'string') {
		try {
			v = JSON.parse(v);
		} catch {
			return {};
		}
	}
	return v && typeof v === 'object' && !Array.isArray(v) ? (v as Record<string, unknown>) : {};
};
const str = (v: unknown) => (typeof v === 'string' ? v.trim() : '');
const num = (v: unknown) => (typeof v === 'number' && Number.isFinite(v) ? v : 0);
const lines = (s: string) => s.split('\n').filter((l) => l.trim()).length;

/** Reads a saved tool result: how many items it found, or that it failed. */
function readOutput(tool: string, raw: unknown): Pick<Step, 'count' | 'failed'> {
	const out = asObject(raw);
	if (str(out.error)) return { count: null, failed: true };
	if (!counted.has(tool)) return { count: null, failed: false };
	if (out.drafted) return { count: num(out.items), failed: false };
	if (typeof out.total === 'number') return { count: out.total, failed: false };
	if (typeof out.cards === 'string') return { count: lines(out.cards), failed: false };
	return { count: null, failed: false };
}

/**
 * Reads the stream's short form of a call's arguments ("genre: Comedy,
 * yearTo: 1929") back into fields, so a running turn is worded like a saved
 * one. Values that hold ", word: " are cut there; the words are only a hint.
 */
export function parseInput(summary: string): Record<string, unknown> {
	const fields: Record<string, unknown> = {};
	for (const m of summary.matchAll(/(\w+): (.*?)(?=, \w+: |$)/g)) {
		const v = m[2];
		fields[m[1]] = /^-?\d+$/.test(v) ? Number(v) : v;
	}
	return fields;
}

/** Reads the stream's short form of a result ("7 of 30 items", "drafted 7 items"). */
function readSummary(tool: string, summary: string): Pick<Step, 'count' | 'failed'> {
	if (summary.startsWith('error:')) return { count: null, failed: true };
	if (!counted.has(tool)) return { count: null, failed: false };
	const m = /^(?:drafted )?(\d+)(?: of (\d+))? items$/.exec(summary);
	return { count: m ? Number(m[2] ?? m[1]) : null, failed: false };
}

/** The running turn's calls as steps. */
export function liveSteps(tools: ToolLine[]): Step[] {
	return tools.map((t) => ({
		tool: t.tool,
		input: parseInput(t.input),
		...(t.done ? readSummary(t.tool, t.summary) : { count: null, failed: false }),
		done: t.done
	}));
}

/** The calls of saved assistant messages, each matched with its saved result. */
export function savedSteps(messages: Message[]): Step[] {
	const results = new Map<string, unknown>();
	for (const m of messages) for (const r of m.toolResults ?? []) results.set(r.callId, r.output);
	return messages.flatMap((m) =>
		(m.toolCalls ?? []).map((c) => ({
			tool: c.name,
			input: asObject(c.input),
			...readOutput(c.name, results.get(c.id)),
			done: true
		}))
	);
}

/**
 * What a filter asked for, in the library's words: "comedy movies by Buster
 * Keaton before 1930", "movies of 90 minutes or less", "drama shows".
 */
function filterWords(input: Record<string, unknown>, many: string): string {
	const genre = str(input.genre).toLowerCase();
	const parts = [genre ? `${genre} ${many}` : many];
	const add = (word: string, v: unknown) => str(v) && parts.push(`${word} ${str(v)}`);
	add('by', input.director);
	add('with', input.actor);
	add('from', input.studio);
	add('in', input.collection);
	add('labeled', input.label);
	const [year, from, to] = [num(input.year), num(input.yearFrom), num(input.yearTo)];
	if (year) parts.push(`from ${year}`);
	else if (from && to) parts.push(from === to ? `from ${from}` : `from ${from} to ${to}`);
	else if (to) parts.push(`before ${to + 1}`);
	else if (from) parts.push(`from ${from} on`);
	const [least, most] = [num(input.minMinutes), num(input.maxMinutes)];
	if (least && most) parts.push(`of ${least} to ${most} minutes`);
	else if (most) parts.push(`of ${most} minutes or less`);
	else if (least) parts.push(`of ${least} minutes or more`);
	return genre || parts.length > 1 ? parts.join(' ') : '';
}

/**
 * One step in words, past tense once it is done: "Searched Movies for
 * “heists”". mediaType is the library's, for its words: movies or shows.
 */
export function stepWords(step: Step, library: string, mediaType?: string): string {
	const d = step.done;
	const { input } = step;
	const { many } = nouns(mediaType);
	switch (step.tool) {
		case 'filter_library': {
			const what = filterWords(input, many);
			return `${d ? 'Looked' : 'Looking'} through ${library}${what ? ` for ${what}` : ''}`;
		}
		case 'search_library': {
			const q = str(input.query);
			return `${d ? 'Searched' : 'Searching'} ${library}${q ? ` for “${q}”` : ''}`;
		}
		case 'similar_items':
			return `${d ? 'Found' : 'Finding'} ${many} in ${library} like this one`;
		case 'inspect_items': {
			const n = Array.isArray(input.items) ? input.items.length : 0;
			return `${d ? 'Checked' : 'Checking'} the details of ${n ? countOf(n, mediaType) : `some ${many}`}`;
		}
		case 'suggest_candidates': {
			const kind = str(input.type);
			return `${d ? 'Looked' : 'Looking'} at ${kind ? `${kind} ` : ''}groups in ${library}`;
		}
		case 'draft_proposal': {
			const title = str(input.title);
			return `${d ? 'Drafted' : 'Drafting'} ${title || 'a list'}`;
		}
		case 'list_collections':
			return `${d ? 'Looked' : 'Looking'} at the collections in ${library}`;
		case 'draft_addition': {
			const title = str(input.collection);
			return `${d ? 'Drafted' : 'Drafting'} ${many} to add to ${title || 'a collection'}`;
		}
		case 'ask_user':
			return d ? 'Asked you a question' : 'Asking you a question';
		default:
			return d ? 'Looked something up' : 'Looking something up';
	}
}

/** A step with its outcome: "Looked through Movies · 7 films". */
export function stepLine(step: Step, library: string, mediaType?: string): string {
	return withOutcome(stepWords(step, library, mediaType), step, mediaType);
}

function withOutcome(
	words: string,
	step: Pick<Step, 'count' | 'failed' | 'done'>,
	mediaType?: string
): string {
	if (step.failed) return `${words} · didn’t work`;
	if (step.count !== null) return `${words} · ${countOf(step.count, mediaType)}`;
	return step.done ? words : `${words}…`;
}

/**
 * The one line a turn's calls fold into: its main call (the first that is
 * not a draft or a question) and the items that call found, or failing
 * that the last count of the turn. A running turn shows its latest call.
 */
export function turnLine(steps: Step[], library: string, mediaType?: string): string {
	const running = steps.findLast((s) => !s.done);
	if (running) return stepLine(running, library, mediaType);
	const main =
		steps.find((s) => !['draft_proposal', 'draft_addition', 'ask_user'].includes(s.tool)) ??
		steps[0];
	if (!main) return '';
	const count = main.count ?? steps.findLast((s) => s.count !== null)?.count ?? null;
	return withOutcome(stepWords(main, library, mediaType), { ...main, count }, mediaType);
}
