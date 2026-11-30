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
type Status = { synced?: boolean; jobs?: number; categorized?: boolean; enabled?: boolean };
const home = ({ synced = true, jobs = 0, categorized = true, enabled = true }: Status = {}) => ({
	...library(synced ? '2026-11-25T10:00:00Z' : null),
	enabled,
	index: { state: 'ready' as const, itemsEmbedded: 20, itemsTotal: 20 },
	jobs: Array.from({ length: jobs }, (_, i) => ({
		id: `j${i}`,
		type: 'index.library',
		status: 'running' as const,
		attempts: 1,
		progressDone: 0,
		progressTotal: 0,
		error: ''
	})),
	lastCategorize: categorized
		? {
				jobId: 'c1',
				status: 'succeeded' as const,
				finishedAt: '2026-11-25T10:05:00Z'
			}
		: undefined,
	stagedProposals: 2
});
const facts = (f: Partial<SetupFacts>): SetupFacts => ({
	connected: 0,
	libraries: [],
	syncing: false,
	roles: null,
	home: [],
	...f
});
const done = (f: SetupFacts) => Object.fromEntries(setupSteps(f).map((s) => [s.id, s.done]));
const synced = library('2026-11-25T10:00:00Z');

describe('setupSteps', () => {
	it('gives a member two steps and an admin the libraries and the model too', () => {
		expect(setupSteps(facts({})).map((s) => s.id)).toEqual(['server', 'first-look']);
		expect(setupSteps(facts({ roles: roles() })).map((s) => s.title)).toEqual([
			'Connect your Plex server',
			'Pick the libraries to organise',
			'Choose an AI model',
			'First look'
		]);
	});

	it.each([
		[
			'nothing yet',
			facts({ roles: roles(unset) }),
			{ server: false, libraries: false, models: false, 'first-look': false }
		],
		['a connected server', facts({ connected: 1 }), { server: true, 'first-look': false }],
		[
			"an admin's connected server, whose first sync listed its library off",
			facts({ connected: 1, libraries: [{ ...library(null), enabled: false }], roles: roles() }),
			{ server: true, libraries: false, models: true, 'first-look': false }
		],
		[
			'a library that is off',
			facts({ connected: 1, libraries: [{ ...synced, enabled: false }], roles: roles() }),
			{ server: true, libraries: false, models: true, 'first-look': false }
		],
		[
			'a library still syncing',
			facts({ connected: 1, libraries: [synced], syncing: true, home: [home()] }),
			{ server: true, 'first-look': false }
		],
		[
			'a member whose library synced and has nothing running',
			facts({ connected: 1, libraries: [synced], home: [home({ categorized: false })] }),
			{ server: true, 'first-look': true }
		],
		[
			'a library still indexing',
			facts({ connected: 1, libraries: [synced], roles: roles(), home: [home({ jobs: 1 })] }),
			{ server: true, libraries: true, models: true, 'first-look': false }
		],
		[
			'an admin whose library was never auto-categorized',
			facts({
				connected: 1,
				libraries: [synced],
				roles: roles(),
				home: [home({ categorized: false })]
			}),
			{ server: true, libraries: true, models: true, 'first-look': false }
		],
		[
			'an admin whose library synced, indexed and was auto-categorized',
			facts({
				connected: 1,
				libraries: [synced],
				roles: roles(),
				home: [home(), home({ enabled: false, synced: false, categorized: false })]
			}),
			{ server: true, libraries: true, models: true, 'first-look': true }
		]
	])('with %s', (_, f, want) => {
		expect(done(f)).toEqual(want);
	});

	it('opens the first step not done, or none', () => {
		expect(firstUndone(setupSteps(facts({ connected: 1, roles: roles() })))).toBe('libraries');
		expect(
			firstUndone(setupSteps(facts({ connected: 1, libraries: [synced], home: [home()] })))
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
