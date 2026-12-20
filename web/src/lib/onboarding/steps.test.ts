import { describe, expect, it } from 'vitest';
import {
	countDone,
	firstUndone,
	hasNext,
	modelsReady,
	openAfter,
	setupSteps,
	type SetupFacts
} from './steps';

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
type Status = {
	synced?: boolean;
	jobs?: number;
	jobType?: string;
	categorized?: boolean;
	enabled?: boolean;
};
const home = ({
	synced = true,
	jobs = 0,
	jobType = 'index.library',
	categorized = true,
	enabled = true
}: Status = {}) => ({
	...library(synced ? '2026-11-25T10:00:00Z' : null),
	enabled,
	index: { state: 'ready' as const, itemsEmbedded: 20, itemsTotal: 20 },
	jobs: Array.from({ length: jobs }, (_, i) => ({
		id: `j${i}`,
		type: jobType,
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
	it('gives a member three steps and an admin the libraries, the model and the webhook too', () => {
		expect(setupSteps(facts({})).map((s) => s.id)).toEqual(['server', 'adopt', 'first-look']);
		expect(setupSteps(facts({ roles: roles() })).map((s) => s.title)).toEqual([
			'Connect your Plex server',
			'Pick the libraries to organize',
			'Choose an AI model',
			'Your collections and playlists in Plex',
			'First look',
			'Get new movies and shows right away'
		]);
	});

	it('makes the adopt and webhook steps optional, the webhook done once Plex has sent an event', () => {
		const optional = (f: SetupFacts) =>
			setupSteps(f)
				.filter((s) => s.optional)
				.map((s) => [s.id, s.done]);
		expect(optional(facts({}))).toEqual([['adopt', false]]);
		expect(optional(facts({ roles: roles() }))).toEqual([
			['adopt', false],
			['webhook', false]
		]);
		expect(optional(facts({ roles: roles(), webhookEventAt: null }))).toEqual([
			['adopt', false],
			['webhook', false]
		]);
		expect(optional(facts({ roles: roles(), webhookEventAt: '2026-11-30T02:00:00Z' }))).toEqual([
			['adopt', false],
			['webhook', true]
		]);
	});

	it('finishes the adopt step once the libraries have synced and nothing is left to adopt or the user adopted or skipped', () => {
		const adopt = (f: Partial<SetupFacts>) =>
			setupSteps(facts({ connected: 1, libraries: [synced], home: [home()], ...f })).find(
				(s) => s.id === 'adopt'
			)!;
		// Not listed yet, or some left: not done, and it never holds setup up.
		expect(adopt({})).toMatchObject({ done: false, optional: true, blocker: '' });
		expect(adopt({ adoptable: 3 }).done).toBe(false);
		expect(adopt({ adoptable: 0 }).done).toBe(true);
		expect(adopt({ adoptable: 3, adoptSeen: true }).done).toBe(true);
		// Before the libraries have synced there is nothing to decide yet.
		expect(adopt({ adoptable: 0, home: [home({ synced: false })] }).done).toBe(false);
		expect(adopt({ adoptSeen: true, syncing: true }).done).toBe(false);
		// It comes before First look, so it does not wait for the index.
		expect(adopt({ adoptable: 0, home: [home({ jobs: 1 })] }).done).toBe(true);
	});

	it.each([
		[
			'nothing yet',
			facts({ roles: roles(unset) }),
			{
				server: false,
				libraries: false,
				models: false,
				'first-look': false,
				adopt: false,
				webhook: false
			}
		],
		[
			'a connected server',
			facts({ connected: 1 }),
			{ server: true, 'first-look': false, adopt: false }
		],
		[
			"an admin's connected server, whose first sync listed its library off",
			facts({ connected: 1, libraries: [{ ...library(null), enabled: false }], roles: roles() }),
			{
				server: true,
				libraries: false,
				models: true,
				'first-look': false,
				adopt: false,
				webhook: false
			}
		],
		[
			'a library that is off',
			facts({ connected: 1, libraries: [{ ...synced, enabled: false }], roles: roles() }),
			{
				server: true,
				libraries: false,
				models: true,
				'first-look': false,
				adopt: false,
				webhook: false
			}
		],
		[
			'a library still syncing',
			facts({ connected: 1, libraries: [synced], syncing: true, home: [home()] }),
			{ server: true, 'first-look': false, adopt: false }
		],
		[
			'a member whose library synced and has nothing running',
			facts({ connected: 1, libraries: [synced], home: [home({ categorized: false })] }),
			{ server: true, 'first-look': true, adopt: false }
		],
		[
			'a library still indexing',
			facts({ connected: 1, libraries: [synced], roles: roles(), home: [home({ jobs: 1 })] }),
			{
				server: true,
				libraries: true,
				models: true,
				'first-look': false,
				adopt: false,
				webhook: false
			}
		],
		[
			'an admin whose library synced and indexed but was never auto-categorized',
			facts({
				connected: 1,
				libraries: [synced],
				roles: roles(),
				home: [home({ categorized: false })]
			}),
			{
				server: true,
				libraries: true,
				models: true,
				'first-look': true,
				adopt: false,
				webhook: false
			}
		],
		[
			'an admin whose first auto-categorize run is still going',
			facts({
				connected: 1,
				libraries: [synced],
				roles: roles(),
				home: [home({ categorized: false, jobs: 1, jobType: 'proposals.categorize' })]
			}),
			{
				server: true,
				libraries: true,
				models: true,
				'first-look': true,
				adopt: false,
				webhook: false
			}
		],
		[
			'an admin whose library synced, indexed and was auto-categorized',
			facts({
				connected: 1,
				libraries: [synced],
				roles: roles(),
				home: [home(), home({ enabled: false, synced: false, categorized: false })]
			}),
			{
				server: true,
				libraries: true,
				models: true,
				'first-look': true,
				adopt: false,
				webhook: false
			}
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

	it('never opens an optional step by itself once every needed step is done', () => {
		const admin = facts({ connected: 1, libraries: [synced], roles: roles(), home: [home()] });
		expect(setupSteps(admin).find((s) => s.id === 'webhook')?.done).toBe(false);
		expect(setupSteps(admin).find((s) => s.id === 'adopt')?.done).toBe(false);
		expect(firstUndone(setupSteps(admin))).toBeNull();
	});

	it('opens the adopt step before First look while there is something to adopt', () => {
		const indexing = facts({
			connected: 1,
			libraries: [synced],
			roles: roles(),
			home: [home({ jobs: 1 })]
		});
		expect(firstUndone(setupSteps({ ...indexing, adoptable: 2 }))).toBe('adopt');
		expect(firstUndone(setupSteps({ ...indexing, adoptable: 2, adoptSeen: true }))).toBe(
			'first-look'
		);
		expect(firstUndone(setupSteps({ ...indexing, adoptable: 0 }))).toBe('first-look');
		// A needed step before it comes first.
		expect(firstUndone(setupSteps({ ...indexing, connected: 0, adoptable: 2 }))).toBe('server');
	});
});

describe('countDone', () => {
	it('counts only the steps setup needs, so an optional step never counts against the user', () => {
		const admin = facts({ connected: 1, libraries: [synced], roles: roles(), home: [home()] });
		expect(countDone(setupSteps(admin))).toEqual({ done: 4, total: 4 });
		expect(countDone(setupSteps({ ...admin, connected: 0 }))).toEqual({ done: 3, total: 4 });
		// Done or not, the optional step is not in the count.
		expect(countDone(setupSteps({ ...admin, webhookEventAt: '2026-11-30T02:00:00Z' }))).toEqual({
			done: 4,
			total: 4
		});
		expect(countDone(setupSteps(facts({ connected: 1 })))).toEqual({ done: 1, total: 2 });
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

describe('openAfter', () => {
	const admin = facts({ connected: 1, libraries: [synced], roles: roles(unset), home: [home()] });

	it('keeps the models step open when its last model is picked', () => {
		const before = setupSteps(admin);
		const open = firstUndone(before);
		expect(open).toBe('models');
		const after = setupSteps({ ...admin, roles: roles() });
		expect(after.find((s) => s.id === 'models')).toMatchObject({ done: true, blocker: '' });
		// The data changed but nothing was pressed, so the open step is the
		// same; only a press moves it, as on the page.
		expect(firstUndone(after)).toBeNull();
		expect(openAfter(after, open, { continue: 'models' })).toBe('adopt');
	});

	it('opens the next step on Continue, and nothing after the last', () => {
		const steps = setupSteps(admin);
		expect(openAfter(steps, 'server', { continue: 'server' })).toBe('libraries');
		expect(openAfter(steps, 'libraries', { continue: 'libraries' })).toBe('models');
		expect(openAfter(steps, 'models', { continue: 'models' })).toBe('adopt');
		expect(openAfter(steps, 'adopt', { continue: 'adopt' })).toBe('first-look');
		expect(openAfter(steps, 'first-look', { continue: 'first-look' })).toBe('webhook');
		expect(openAfter(steps, 'webhook', { continue: 'webhook' })).toBeNull();
		const member = setupSteps(facts({ connected: 1 }));
		expect(openAfter(member, 'server', { continue: 'server' })).toBe('adopt');
		expect(openAfter(member, 'adopt', { continue: 'adopt' })).toBe('first-look');
		expect(openAfter(member, 'first-look', { continue: 'first-look' })).toBeNull();
	});

	it('opens a step by its header, and closes the open one', () => {
		const steps = setupSteps(admin);
		expect(openAfter(steps, 'models', { toggle: 'server' })).toBe('server');
		expect(openAfter(steps, 'server', { toggle: 'server' })).toBeNull();
		expect(openAfter(steps, null, { toggle: 'models' })).toBe('models');
	});

	it('opens the first step not done again on reload', () => {
		const steps = setupSteps({ ...admin, roles: roles() });
		expect(firstUndone(steps)).toBeNull();
		expect(firstUndone(setupSteps({ ...admin, connected: 0 }))).toBe('server');
	});

	it('gives every step but the last a Continue', () => {
		const steps = setupSteps(admin);
		expect(steps.map((s) => hasNext(steps, s.id))).toEqual([true, true, true, true, true, false]);
		const member = setupSteps(facts({ connected: 1 }));
		expect(member.map((s) => hasNext(member, s.id))).toEqual([true, true, false]);
	});
});

describe('blocker', () => {
	const blockers = (f: SetupFacts) =>
		Object.fromEntries(setupSteps(f).map((s) => [s.id, s.blocker]));

	it('says why each step cannot continue yet', () => {
		expect(blockers(facts({ roles: [] }))).toEqual({
			server: 'Connect a server to continue.',
			libraries: 'Turn on at least one library to continue.',
			models: 'Add a provider to continue.',
			'first-look': 'Continue once your libraries have synced and indexed.',
			adopt: '',
			webhook: ''
		});
	});

	it('names the jobs still without a model', () => {
		const none = roles(unset).map((r) => ({ ...r, ...unset }));
		const models = (r: SetupFacts['roles']) =>
			setupSteps(facts({ roles: r })).find((s) => s.id === 'models')?.blocker;
		expect(models(none)).toBe(
			'Pick a provider and a model for Chat, Auto-categorize and Search index to continue.'
		);
		expect(models(none.map((r) => (r.role === 'embed' ? { ...r, ...set } : r)))).toBe(
			'Pick a provider and a model for Chat and Auto-categorize to continue.'
		);
		expect(models(roles(unset))).toBe(
			'Pick a provider and a model for Auto-categorize to continue.'
		);
		expect(models(roles())).toBe('');
	});
});

describe('the models step', () => {
	const models = (checks: SetupFacts['checks']) =>
		setupSteps(facts({ roles: roles(), checks })).find((s) => s.id === 'models')!;
	const failed = (reason: string, kind = 'auth') => ({
		ok: false,
		reason,
		kind,
		providerId: 'p1',
		model: 'llama3'
	});
	const rejected = 'Anthropic rejected the API key. Check it in the provider.';

	it('is done only when every job has a model and no check failed or is running', () => {
		expect(models({}).done).toBe(true);
		expect(models({ chat: { ok: true, reason: '', providerId: 'p1', model: 'llama3' } }).done).toBe(
			true
		);
		expect(models({ chat: 'checking' })).toMatchObject({
			done: false,
			blocker: 'Checking the models…'
		});
		expect(models({ categorize: failed(rejected) })).toMatchObject({
			done: false,
			blocker: `Auto-categorize isn't working: ${rejected}`
		});
	});

	it('gives a reason shared by every failed job once', () => {
		expect(models({ chat: failed(rejected), categorize: failed(rejected) }).blocker).toBe(
			`Chat and Auto-categorize aren't working: ${rejected}`
		);
		expect(
			models({ chat: failed(rejected), categorize: failed("Couldn't reach x.", 'unreachable') })
				.blocker
		).toBe("Chat and Auto-categorize aren't working. See each job above.");
	});
});
