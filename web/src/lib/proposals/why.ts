import type { components } from '$lib/api/schema';

export type ProposalWhy = components['schemas']['ProposalWhy'];

const films = (n: number) => (n === 1 ? '1 film' : `${n} films`);

/**
 * The lines of the "Why Mithrandir suggested this" box, from what the
 * proposal holds: where it came from and how its films sit in existing Plex
 * collections. Its explanation is the description shown above the box.
 */
export function whyLines(why: ProposalWhy): string[] {
	const lines = [
		why.source === 'chat'
			? `Drafted in chat, with ${films(why.itemCount)}.`
			: `Auto-categorize found ${films(why.itemCount)} that belong together.`
	];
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
