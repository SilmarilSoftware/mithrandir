import { describe, expect, it } from 'vitest';
import { driftNote, films } from './drift';

describe('driftNote', () => {
	it.each([
		['in_sync', 'collection', 'success', 'Plex holds exactly the films Mithrandir added.'],
		[
			'drifted',
			'collection',
			'danger',
			'Someone changed this collection in Plex since Mithrandir added it.'
		],
		['missing', 'playlist', 'danger', 'The last sync did not find this playlist in Plex.'],
		['unknown', 'collection', 'neutral', 'Not compared with Plex yet. The next sync checks it.'],
		['unknown', 'playlist', 'neutral', 'Mithrandir does not compare playlists with Plex yet.']
	] as const)('%s %s', (status, kind, tone, text) => {
		expect(driftNote({ status }, kind)).toEqual({ tone, text });
	});
});

describe('films', () => {
	it('counts films', () => {
		expect(films(1)).toBe('1 film');
		expect(films(7)).toBe('7 films');
	});
});
