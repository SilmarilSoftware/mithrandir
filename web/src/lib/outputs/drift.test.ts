import { describe, expect, it } from 'vitest';
import { driftNote, films } from './drift';

describe('driftNote', () => {
	it.each([
		[
			'in_sync',
			'collection',
			'success',
			'Plex holds exactly the films Mithrandir added.',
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
			'Mithrandir does not compare playlists with Plex yet.',
			'not compared with Plex'
		]
	] as const)('%s %s', (status, kind, tone, text, short) => {
		expect(driftNote({ status }, kind)).toEqual({ tone, text, short });
	});
});

describe('films', () => {
	it('counts films', () => {
		expect(films(1)).toBe('1 film');
		expect(films(7)).toBe('7 films');
	});
});
