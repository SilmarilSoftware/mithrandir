import { describe, expect, it } from 'vitest';
import { firstUndone, modelsReady, setupSteps, type SetupFacts } from './steps';

const library = (syncedAt: string | null) => ({
	id: 'l1',
	connectionId: 'c1',
	serverName: 'Basement',
	title: 'Movies',
	mediaType: 'movie',
	enabled: true,
	itemCount: 20,
	syncedAt,
	syncState: syncedAt ? ('synced' as const) : ('never' as const)
});
type Pick = { providerId: string | null; model: string | null };
const set: Pick = { providerId: 'p1', model: 'llama3' };
const unset: Pick = { providerId: null, model: null };
const roles = (categorize = set) => [
	{ role: 'chat' as const, ...set },
	{ role: 'categorize' as const, ...categorize },
	{ role: 'embed' as const, ...set }
];
const facts = (f: Partial<SetupFacts>): SetupFacts => ({
	connected: 0,
	libraries: [],
	syncing: false,
	roles: null,
	...f
});
const done = (f: SetupFacts) => Object.fromEntries(setupSteps(f).map((s) => [s.id, s.done]));

describe('setupSteps', () => {
	it('gives a member two steps and an admin a third for the model', () => {
		expect(setupSteps(facts({})).map((s) => s.id)).toEqual(['server', 'libraries']);
		expect(setupSteps(facts({ roles: roles() })).map((s) => s.id)).toEqual([
			'server',
			'libraries',
			'models'
		]);
	});

	it.each([
		[
			'nothing yet',
			facts({ roles: roles(unset) }),
			{ server: false, libraries: false, models: false }
		],
		['a connected server', facts({ connected: 1 }), { server: true, libraries: false }],
		[
			'a library that has never synced',
			facts({ connected: 1, libraries: [library(null)] }),
			{ server: true, libraries: false }
		],
		[
			'a synced library with a sync still running',
			facts({ connected: 1, libraries: [library('2026-11-25T10:00:00Z')], syncing: true }),
			{ server: true, libraries: false }
		],
		[
			'a synced library and every model picked',
			facts({ connected: 1, libraries: [library('2026-11-25T10:00:00Z')], roles: roles() }),
			{ server: true, libraries: true, models: true }
		]
	])('with %s', (_, f, want) => {
		expect(done(f)).toEqual(want);
	});

	it('opens the first step not done, or none', () => {
		const steps = setupSteps(facts({ connected: 1, roles: roles() }));
		expect(firstUndone(steps)).toBe('libraries');
		expect(
			firstUndone(setupSteps(facts({ connected: 1, libraries: [library('2026-11-25T10:00:00Z')] })))
		).toBeNull();
	});
});

describe('modelsReady', () => {
	it('needs a provider and a model for every role', () => {
		expect(modelsReady(roles())).toBe(true);
		expect(modelsReady(roles(unset))).toBe(false);
		expect(modelsReady(roles({ providerId: 'p1', model: null }))).toBe(false);
		expect(modelsReady([])).toBe(false);
	});
});
