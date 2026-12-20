import type { components } from '#lib/api/schema.js';
import { countOf } from '#lib/library/nouns.ts';

export type ProposalWhy = components['schemas']['ProposalWhy'];

/** Where the proposal came from. addsTo names the collection an addition adds to. */
function firstLine(why: ProposalWhy, addsTo: string, mediaType: string): string {
	const n = countOf(why.itemCount, mediaType);
	const agent = why.agent || 'an agent';
	if (addsTo && why.source === 'agent') return `Drafted by ${agent}, to add ${n} to ${addsTo}.`;
	if (addsTo && why.source === 'chat') return `Drafted in chat, to add ${n} to ${addsTo}.`;
	if (addsTo) {
		const fits = why.itemCount === 1 ? 'it looks like it belongs' : 'they look like they belong';
		return `New in Plex, and ${fits} in ${addsTo}.`;
	}
	if (why.source === 'agent') return `Drafted by ${agent}, with ${n}.`;
	if (why.source === 'chat') return `Drafted in chat, with ${n}.`;
	return `Auto-categorize found ${n} that belong together.`;
}

/**
 * The lines of the "Why Mithrandir suggested this" box, from what the
 * proposal holds: where it came from and how its films sit in existing Plex
 * collections. Its explanation is the description shown above the box.
 */
export function whyLines(why: ProposalWhy, addsTo = '', mediaType = 'movie'): string[] {
	const lines = [firstLine(why, addsTo, mediaType)];
	const collections = why.collections ?? [];
	if (why.inCollectionCount === 0) {
		lines.push(
			why.itemCount === 1
				? 'It is not in a Plex collection yet.'
				: 'None of them are in a Plex collection yet.'
		);
	} else {
		const named = collections
			.slice(0, 3)
			.map((c) => `${c.title} (${c.itemCount})`)
			.join(', ');
		const more = collections.length > 3 ? ` and ${collections.length - 3} more` : '';
		lines.push(
			`${why.inCollectionCount} of them ${why.inCollectionCount === 1 ? 'is' : 'are'} already in a Plex collection: ${named}${more}.`
		);
	}
	return lines;
}
