import type { components } from '#lib/api/schema.js';
import { nouns } from '#lib/library/nouns.ts';

export type OutputSummary = components['schemas']['OutputSummary'];
export type OutputDetail = components['schemas']['OutputDetail'];
export type OutputDrift = components['schemas']['OutputDrift'];
export type OutputKind = OutputSummary['kind'];

export const kindLabel: Record<OutputKind, string> = {
	collection: 'Collection',
	playlist: 'Playlist'
};

/**
 * What the detail page says about how Plex compares with what Mithrandir
 * added: a sentence, and a few words for the line under the title.
 */
export function driftNote(
	drift: Pick<OutputDrift, 'status'>,
	kind: OutputKind,
	mediaType = 'movie'
): { tone: 'neutral' | 'success' | 'danger'; text: string; short: string } {
	const noun = kind === 'collection' ? 'collection' : 'playlist';
	switch (drift.status) {
		case 'in_sync':
			return {
				tone: 'success',
				text: `Plex holds exactly the ${nouns(mediaType).many} Mithrandir added.`,
				short: 'in step with Plex'
			};
		case 'drifted':
			return {
				tone: 'danger',
				text: `Someone changed this ${noun} in Plex since Mithrandir added it.`,
				short: 'changed in Plex'
			};
		case 'missing':
			return {
				tone: 'danger',
				text: `The last sync did not find this ${noun} in Plex.`,
				short: 'missing from Plex'
			};
		default:
			return {
				tone: 'neutral',
				text: 'Not compared with Plex yet. The next sync checks it.',
				short: 'not checked yet'
			};
	}
}
