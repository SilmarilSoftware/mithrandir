import { describe, expect, it } from 'vitest';
import type { components } from '#lib/api/schema.js';
import { adoptGroups, kinds, pickedText, things } from './adopt';

type Adoptable = components['schemas']['LibraryAdoptable'];

const row = (
	libraryId: string,
	title: string,
	kind: Adoptable['kind'] = 'collection'
): Adoptable => ({
	libraryId,
	libraryTitle: 'Movies',
	mediaType: 'movie',
	kind,
	ratingKey: title,
	title,
	itemCount: 3,
	posters: null
});
const lib = (id: string, title: string, connectionId: string, serverName: string) => ({
	id,
	title,
	connectionId,
	serverName
});
const server = (name: string, connectionId: string, role: 'owner' | 'shared') => ({
	machineIdentifier: name,
	name,
	role,
	connectionId,
	listed: true
});

describe('adoptGroups', () => {
	it('makes one drawer per library, in the list order, and no heading with one server', () => {
		const g = adoptGroups(
			[row('a', 'Ghibli'), row('m', 'Alien'), row('m', 'Date night', 'playlist')],
			[lib('a', 'Anime Movies', 'c1', 'choicetv'), lib('m', 'Movies', 'c1', 'choicetv')],
			[server('choicetv', 'c1', 'owner')]
		);
		expect(g.many).toBe(false);
		expect(g.servers).toHaveLength(1);
		expect(g.servers[0].libraries.map((d) => [d.name, d.rows.map((r) => r.title)])).toEqual([
			['Anime Movies', ['Ghibli']],
			['Movies', ['Alien', 'Date night']]
		]);
	});

	it('puts owned servers first, then by name, and names each library with its server', () => {
		const g = adoptGroups(
			[row('j', 'Watch later', 'playlist'), row('z', 'Bond'), row('m', 'Alien')],
			[
				lib('j', 'Movies', 'c3', 'JVision'),
				lib('z', 'Films', 'c2', 'zeta'),
				lib('m', 'Movies', 'c1', 'choicetv')
			],
			[
				server('JVision', 'c3', 'shared'),
				server('zeta', 'c2', 'owner'),
				server('choicetv', 'c1', 'owner')
			]
		);
		expect(g.many).toBe(true);
		expect(g.servers.map((s) => [s.server, s.note])).toEqual([
			['choicetv', 'Your server'],
			['zeta', 'Your server'],
			['JVision', 'Shared with you · only your own playlists']
		]);
		expect(g.servers.map((s) => s.libraries[0].name)).toEqual([
			'Movies · choicetv',
			'Films · zeta',
			'Movies · JVision'
		]);
		expect(g.servers[2].libraries[0].title).toBe('Movies');
	});
});

describe('words', () => {
	const list = [row('m', 'A'), row('m', 'B'), row('m', 'C', 'playlist')];
	it('names the kinds there are', () => {
		expect(things(list)).toBe('2 collections and 1 playlist');
		expect(kinds(list)).toBe('2 collections, 1 playlist');
		expect(kinds([row('m', 'C', 'playlist')])).toBe('1 playlist');
	});
	it('says how much of a drawer is picked', () => {
		expect(pickedText(3, 3)).toBe('All selected');
		expect(pickedText(0, 3)).toBe('None selected');
		expect(pickedText(2, 3)).toBe('2 of 3');
	});
});
