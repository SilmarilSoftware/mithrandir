import { describe, expect, it } from 'vitest';
import { driftNote } from './drift';

describe('driftNote', () => {
	it.each([
		[
			'in_sync',
			'collection',
			'success',
			'Plex holds exactly the movies Mithrandir added.',
			'in step with Plex'
		],
		[
			'drifted',
			'collection',
			'danger',
			'Someone changed this collection in Plex since Mithrandir added it.',
			'changed in Plex'
		],
		[
			'missing',
			'playlist',
			'danger',
			'The last sync did not find this playlist in Plex.',
			'missing from Plex'
		],
		[
			'unknown',
			'collection',
			'neutral',
			'Not compared with Plex yet. The next sync checks it.',
			'not checked yet'
		],
		[
			'unknown',
			'playlist',
			'neutral',
			'Not compared with Plex yet. The next sync checks it.',
			'not checked yet'
		]
	] as const)('%s %s', (status, kind, tone, text, short) => {
		expect(driftNote({ status }, kind)).toEqual({ tone, text, short });
	});
});

describe('driftNote in a TV library', () => {
	it('speaks of shows', () => {
		expect(driftNote({ status: 'in_sync' }, 'collection', 'show').text).toBe(
			'Plex holds exactly the shows Mithrandir added.'
		);
	});
});
