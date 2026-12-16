import type { components } from '#lib/api/schema.js';
import { nouns } from './nouns';

export type IndexStatus = components['schemas']['IndexStatusOutputBody'];

/**
 * One short phrase on how much of a library chat can search by meaning, in
 * the words of its media type.
 */
export function indexPhrase(status: IndexStatus, mediaType?: string): string {
	const { many } = nouns(mediaType);
	if (status.unavailable) return 'No search index: no embedding model is picked';
	switch (status.state) {
		case 'building':
			if (status.job?.status === 'running' && status.job.progressTotal > 0) {
				return `Indexing: ${status.job.progressDone} of ${status.job.progressTotal} changed ${many}`;
			}
			return 'Indexing';
		case 'ready':
			return `${status.itemsEmbedded} of ${status.itemsTotal} ${many} ready for chat`;
		case 'failed':
			return 'Indexing stopped; it continues after the next sync';
		default:
			return 'Not indexed yet';
	}
}
