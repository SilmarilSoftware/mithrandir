import type { components } from '#lib/api/schema.js';

export type ProposalWhy = components['schemas']['ProposalWhy'];

const films = (n: number) => (n === 1 ? '1 film' : `${n} films`);

/** Where the proposal came from. addsTo names the collection an addition adds to. */
function firstLine(why: ProposalWhy, addsTo: string): string {
	const n = films(why.itemCount);
	if (addsTo && why.source === 'chat') return `Drafted in chat, to add ${n} to ${addsTo}.`;
	if (addsTo) {
		const fits = why.itemCount === 1 ? 'it looks like it belongs' : 'they look like they belong';
		return `New in Plex, and ${fits} in ${addsTo}.`;
	}
	if (why.source === 'chat') return `Drafted in chat, with ${n}.`;
	return `Auto-categorize found ${n} that belong together.`;
}

/**
 * The lines of the "Why Mithrandir suggested this" box, from what the
 * proposal holds: where it came from and how its films sit in existing Plex
 * collections. Its explanation is the description shown above the box.
 */
export function whyLines(why: ProposalWhy, addsTo = ''): string[] {
	const lines = [firstLine(why, addsTo)];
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
