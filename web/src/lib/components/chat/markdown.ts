/**
 * A small, safe Markdown subset for chat replies. Model output is untrusted,
 * so this only builds data that Svelte renders as nodes: there is no HTML
 * passthrough, and anything outside the subset (raw HTML, links, images,
 * tables, rules) stays as plain text. Half-finished Markdown, as when a reply
 * is still streaming, also stays as text until it closes.
 *
 * Blocks: paragraphs (single newlines become line breaks), bulleted and
 * numbered lists with one level of nesting, and headings, which render as bold
 * paragraphs. Inline: **bold**, *italic* (or _italic_), `code`, and
 * backslash escapes.
 */

export type Inline =
	| { kind: 'text'; text: string }
	| { kind: 'strong'; children: Inline[] }
	| { kind: 'em'; children: Inline[] }
	| { kind: 'code'; text: string }
	| { kind: 'br' };

export type ListItem = { inlines: Inline[]; list: List | null };

export type List = { kind: 'list'; ordered: boolean; start: number; items: ListItem[] };

export type Block = { kind: 'p'; heading: boolean; inlines: Inline[] } | List;

const itemRe = /^([ \t]*)([-*+]|\d{1,9}[.)])[ \t]+(.*)$/;
const headingRe = /^ {0,3}#{1,6}[ \t]+(.*?)(?:[ \t]+#+)?[ \t]*$/;

/** Splits a reply into blocks of the subset. */
export function parseMarkdown(src: string): Block[] {
	const blocks: Block[] = [];
	let para: string[] = [];
	let list: List | null = null;

	const flushPara = () => {
		if (para.length) blocks.push({ kind: 'p', heading: false, inlines: lines(para) });
		para = [];
	};

	for (const raw of src.replace(/\r\n?/g, '\n').split('\n')) {
		if (!raw.trim()) {
			flushPara();
			list = null;
			continue;
		}
		const heading = headingRe.exec(raw);
		if (heading) {
			flushPara();
			list = null;
			blocks.push({ kind: 'p', heading: true, inlines: parseInline(heading[1]) });
			continue;
		}
		const item = itemRe.exec(raw);
		if (item) {
			flushPara();
			const nested = width(item[1]) >= 2 && list !== null;
			const ordered = /\d/.test(item[2]);
			const entry: ListItem = { inlines: parseInline(item[3]), list: null };
			const start = ordered ? parseInt(item[2], 10) : 1;
			if (nested) {
				const parent = list!.items.at(-1)!;
				if (!parent.list || parent.list.ordered !== ordered)
					parent.list = { kind: 'list', ordered, start, items: [] };
				parent.list.items.push(entry);
			} else {
				if (!list || list.ordered !== ordered) {
					list = { kind: 'list', ordered, start, items: [] };
					blocks.push(list);
				}
				list.items.push(entry);
			}
			continue;
		}
		if (list && /^[ \t]/.test(raw)) {
			// An indented line under an item carries that item on.
			const parent: ListItem = list.items.at(-1)!;
			const last = parent.list?.items.at(-1) ?? parent;
			last.inlines.push({ kind: 'br' }, ...parseInline(raw.trim()));
			continue;
		}
		list = null;
		para.push(raw.trim());
	}
	flushPara();
	return blocks;
}

function width(indent: string): number {
	return indent.replace(/\t/g, '    ').length;
}

function lines(ls: string[]): Inline[] {
	return ls.flatMap((l, i) => (i ? [{ kind: 'br' as const }, ...parseInline(l)] : parseInline(l)));
}

const punct = /[!-/:-@[-`{-~]/;
const isWord = (c: string | undefined) => !!c && /[\p{L}\p{N}]/u.test(c);
const isSpace = (c: string | undefined) => !c || /\s/.test(c);

/** Parses the inline subset of one line; unclosed markers stay as text. */
export function parseInline(src: string): Inline[] {
	const out: Inline[] = [];
	let text = '';
	const flush = () => {
		if (text) out.push({ kind: 'text', text });
		text = '';
	};

	let i = 0;
	while (i < src.length) {
		const c = src[i];
		if (c === '\\' && punct.test(src[i + 1] ?? '')) {
			text += src[i + 1];
			i += 2;
			continue;
		}
		if (c === '`') {
			const close = src.indexOf('`', i + 1);
			if (close > i + 1) {
				flush();
				out.push({ kind: 'code', text: src.slice(i + 1, close) });
				i = close + 1;
				continue;
			}
		}
		if ((c === '*' || c === '_') && src[i + 1] === c) {
			const close = closing(src, i + 2, c + c);
			if (close > 0) {
				flush();
				out.push({ kind: 'strong', children: parseInline(src.slice(i + 2, close)) });
				i = close + 2;
				continue;
			}
		} else if (c === '*' || c === '_') {
			const close = closing(src, i + 1, c);
			if (close > 0) {
				flush();
				out.push({ kind: 'em', children: parseInline(src.slice(i + 1, close)) });
				i = close + 1;
				continue;
			}
		}
		text += c;
		i++;
	}
	flush();
	return out;
}

/**
 * Finds where a run opened at `from` closes, or -1. The run must not start or
 * end with a space, `_` must sit at word edges (so snake_case stays text), and
 * a closer at the start of a longer run moves to its end (`***x***`).
 */
function closing(src: string, from: number, mark: string): number {
	const ch = mark[0];
	if (isSpace(src[from])) return -1;
	if (ch === '_' && isWord(src[from - mark.length - 1])) return -1;
	let at = from;
	while (at < src.length) {
		let close = src.indexOf(mark, at);
		if (close < 0) return -1;
		while (src[close + mark.length] === ch) close++;
		if (mark.length === 1 && src[close - 1] === ch) {
			// A lone `*` cannot close on the tail of `**`.
			at = close + 1;
			continue;
		}
		const ok =
			close > from && !isSpace(src[close - 1]) && !(ch === '_' && isWord(src[close + mark.length]));
		if (ok) return close;
		at = close + 1;
	}
	return -1;
}
