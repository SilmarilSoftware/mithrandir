import { describe, expect, it } from 'vitest';
import { byServer, libraryNames, manyServers } from './names';

const choicetv = [
	{ id: 'a', title: 'Anime Movies', serverName: 'choicetv' },
	{ id: 'b', title: 'Movies', serverName: 'choicetv' }
];
const jvision = { id: 'c', title: 'Movies', serverName: 'JVision' };

describe('libraryNames', () => {
	it('uses the bare title with one server', () => {
		expect(manyServers(choicetv)).toBe(false);
		expect([...libraryNames(choicetv).values()]).toEqual(['Anime Movies', 'Movies']);
	});

	it('adds the server to every name with two or more servers', () => {
		const all = [...choicetv, jvision];
		expect(manyServers(all)).toBe(true);
		expect(Object.fromEntries(libraryNames(all))).toEqual({
			a: 'Anime Movies · choicetv',
			b: 'Movies · choicetv',
			c: 'Movies · JVision'
		});
	});

	it('leaves libraries without a server name alone', () => {
		expect(libraryNames([{ id: 'x', title: 'Movies' }]).get('x')).toBe('Movies');
	});
});

describe('byServer', () => {
	it('groups libraries by server in the order servers first appear', () => {
		const groups = byServer([choicetv[0], jvision, choicetv[1]]);
		expect(groups.map((g) => [g.server, g.libraries.map((l) => l.id)])).toEqual([
			['choicetv', ['a', 'b']],
			['JVision', ['c']]
		]);
	});
});
