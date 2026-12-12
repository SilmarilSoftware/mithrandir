import type { components } from '#lib/api/schema.js';

export type IndexStatus = components['schemas']['IndexStatusOutputBody'];

/** One short phrase on how much of a library chat can search by meaning. */
export function indexPhrase(status: IndexStatus): string {
	if (status.unavailable) return 'No search index: no embedding model is picked';
	switch (status.state) {
		case 'building':
			if (status.job?.status === 'running' && status.job.progressTotal > 0) {
				return `Indexing: ${status.job.progressDone} of ${status.job.progressTotal} changed films`;
			}
			return 'Indexing';
		case 'ready':
			return `${status.itemsEmbedded} of ${status.itemsTotal} films ready for chat`;
		case 'failed':
			return 'Indexing stopped; it continues after the next sync';
		default:
			return 'Not indexed yet';
	}
}
