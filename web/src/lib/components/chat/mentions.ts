// @ mentions of the library's collections and playlists in the chat
// composer. The composer shows a mention as plain `@Title`; sending writes
// each picked one as `@[Title](output:ID)`, which the server reads by its ID
// and the message view shows as a link.

/**
 * A collection or playlist the user picked in the composer, and where its
 * `@Title` starts in the text. Each pick keeps its own place, so two picks
 * that share a title keep their own IDs.
 */
export type Mention = { id: string; title: string; start: number };

/** One run of a sent message: plain text, or a mention. */
export type Segment = { text: string } | { mention: { id: string; title: string } };

const sent = /@\[([^[\]\n]{1,200})\]\(output:([A-Za-z0-9_-]{1,64})\)/g;

/** Square brackets would end the mention early, so a title loses them. */
export const mentionTitle = (title: string) =>
	title.replace(/\[/g, '(').replace(/\]/g, ')').replace(/\s+/g, ' ').trim();

/**
 * The mention being typed before the caret: the text after an `@` that
 * starts the message or follows a space or an opening bracket, on one line
 * and at most 60 characters. Null when the caret is not in one.
 */
export function mentionQuery(text: string, caret: number): { start: number; query: string } | null {
	const before = text.slice(0, caret);
	const at = before.lastIndexOf('@');
	if (at < 0 || (at > 0 && !/[\s(["'“‘]/.test(before[at - 1]))) return null;
	const query = before.slice(at + 1);
	if (query.length > 60 || /[\n@]/.test(query) || query.startsWith(' ')) return null;
	return { start: at, query };
}

/** Puts `@Title ` in place of the mention being typed, and where the caret goes. */
export function insertMention(
	text: string,
	start: number,
	caret: number,
	title: string
): { text: string; caret: number } {
	const inserted = `@${mentionTitle(title)} `;
	const rest = text.slice(caret).replace(/^ /, '');
	return { text: text.slice(0, start) + inserted + rest, caret: start + inserted.length };
}

/** The mentions that match a query, titles that start with it first. */
export function matchMentions<T extends { title: string }>(
	all: T[],
	query: string,
	limit = 8
): T[] {
	const q = query.trim().toLowerCase();
	const starts = all.filter((o) => o.title.toLowerCase().startsWith(q));
	const contains = all.filter(
		(o) => !o.title.toLowerCase().startsWith(q) && o.title.toLowerCase().includes(q)
	);
	return [...starts, ...contains].slice(0, limit);
}

const end = (m: Mention) => m.start + m.title.length + 1;

/**
 * Moves the mentions after an edit from `before` to `after`: the text that
 * changed is the part between their common start and common end. A mention
 * before it stays, one after it moves by the change in length, and one the
 * edit touched is dropped.
 */
export function shiftMentions(before: string, after: string, mentions: Mention[]): Mention[] {
	let head = 0;
	while (head < before.length && head < after.length && before[head] === after[head]) head++;
	let tail = 0;
	while (
		tail < before.length - head &&
		tail < after.length - head &&
		before[before.length - 1 - tail] === after[after.length - 1 - tail]
	)
		tail++;
	const changedEnd = before.length - tail;
	const delta = after.length - before.length;
	return mentions.flatMap((m) => {
		if (end(m) <= head) return [m];
		if (m.start >= changedEnd) return [{ ...m, start: m.start + delta }];
		return [];
	});
}

/**
 * Writes each picked mention still in place in the text as
 * `@[Title](output:ID)`. One whose `@Title` was edited, or now runs on into
 * a letter or digit, stays plain text.
 */
export function encodeMentions(text: string, picked: Mention[]): string {
	const intact = picked
		.filter(
			(m) =>
				text.slice(m.start, end(m)) === `@${m.title}` && !/[\p{L}\p{N}]/u.test(text.charAt(end(m)))
		)
		.sort((a, b) => b.start - a.start);
	let out = text;
	let before = Infinity;
	for (const m of intact) {
		if (end(m) > before) continue; // overlaps one already written
		out = `${out.slice(0, m.start)}@[${m.title}](output:${m.id})${out.slice(end(m))}`;
		before = m.start;
	}
	return out;
}

/** Splits a sent message into text and mentions, for the message view. */
export function splitMentions(text: string): Segment[] {
	const out: Segment[] = [];
	let last = 0;
	for (const m of text.matchAll(sent)) {
		if (m.index > last) out.push({ text: text.slice(last, m.index) });
		out.push({ mention: { title: m[1], id: m[2] } });
		last = m.index + m[0].length;
	}
	if (last < text.length) out.push({ text: text.slice(last) });
	return out;
}

/** A sent message back in the composer: its text, each mention as `@Title`, and the mentions. */
export function unsendMentions(message: string): { text: string; mentions: Mention[] } {
	let text = '';
	const mentions: Mention[] = [];
	for (const s of splitMentions(message)) {
		if ('text' in s) {
			text += s.text;
			continue;
		}
		mentions.push({ ...s.mention, start: text.length });
		text += `@${s.mention.title}`;
	}
	return { text, mentions };
}

/** A sent message as people read it, each mention as `@Title`. */
export const plainMentions = (text: string) => text.replace(sent, '@$1');
