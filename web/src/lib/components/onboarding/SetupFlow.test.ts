import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import { ModelSettings, type Provider, type Role } from '#lib/components/models/settings.svelte.ts';
import { SetupFlow } from '#lib/onboarding/flow.svelte.ts';
import { setSession } from '#lib/session.svelte.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi, type Reply } from '#lib/testing/fetch.ts';
import { toasts } from '../ui/toast.svelte';
import SetupFlowView from './SetupFlow.svelte';
import { pickOption } from '#lib/testing/dropdown.ts';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

// The model step asks for the presets to suggest a model for an unpicked job.
const presets = {
	'GET /api/v1/admin/model-provider-presets': { status: 200, body: { presets: [] } }
};
const server = {
	machineIdentifier: 'pms-1',
	name: 'Basement',
	role: 'owner' as const,
	connectionId: null as string | null,
	listed: true
};
const library = {
	id: 'l1',
	connectionId: 'c1',
	serverName: 'Basement',
	title: 'Movies',
	mediaType: 'movie',
	enabled: true,
	itemCount: 20,
	syncedAt: '2026-11-25T18:00:00Z' as string | null,
	syncState: 'synced' as 'synced' | 'syncing' | 'never'
};
const job = (status: 'queued' | 'running' | 'succeeded' | 'failed', error = '') => ({
	id: 'j1',
	type: 'plex.sync',
	status,
	attempts: 1,
	progressDone: 5,
	progressTotal: 20,
	error
});
const ollama: Provider = {
	id: 'p1',
	type: 'ollama',
	name: 'Home Ollama',
	baseUrl: 'http://ollama:11434',
	apiKeySet: false,
	capabilities: { tools: true, jsonSchema: false, streaming: false, contextTokens: 0 },
	monthlyTokenCap: 0,
	createdAt: '2026-11-25T10:00:00Z',
	updatedAt: '2026-11-25T10:00:00Z'
};
const unset: Role[] = (['chat', 'categorize', 'embed'] as const).map((role) => ({
	role,
	providerId: null,
	model: null
}));
const connected = {
	status: 200,
	body: {
		id: 'c1',
		machineIdentifier: 'pms-1',
		name: 'Basement',
		role: 'owner',
		endpoint: 'https://10-0-0-2.example.plex.direct:32400',
		endpointKind: 'local',
		verifiedAt: '2026-11-25T18:00:00Z'
	}
};
const libraries = (body: object): Reply => ({ status: 200, body });
const picked: Role[] = unset.map((r) => ({ ...r, providerId: 'p1', model: 'llama3' }));
const status = (over: object = {}) => ({
	...library,
	index: { state: 'ready' as const, itemsEmbedded: 20, itemsTotal: 20 },
	jobs: [],
	lastCategorize: {
		jobId: 'c9',
		status: 'succeeded' as const,
		finishedAt: '2026-11-25T18:05:00Z'
	},
	stagedProposals: 2,
	...over
});
const home = (...libs: object[]): Reply => ({
	status: 200,
	body: { libraries: libs, stagedProposals: 0 }
});

beforeEach(() => {
	setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok');
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => {
	vi.unstubAllGlobals();
	vi.useRealTimers();
	vi.mocked(goto).mockClear();
});

function renderFlow(init: Partial<ConstructorParameters<typeof SetupFlow>[0]> = {}) {
	const flow = new SetupFlow({
		servers: [{ ...server }],
		serverFailure: '',
		libraries: [],
		syncs: [],
		home: [],
		models: new ModelSettings([], unset),
		...init
	});
	render(SetupFlowView, { flow });
	return flow;
}

const step = (name: string) => screen.getByRole('region', { name });
const header = (name: string) => within(step(name)).getByRole('button', { name: new RegExp(name) });
const isOpen = (name: string) => header(name).getAttribute('aria-expanded') === 'true';
const pick = 'Pick the libraries to organize';
const webhookStep = 'Get new movies and shows right away';
const adoptStep = 'Your collections and playlists in Plex';
const adoptable = (...rows: object[]): Reply => ({ status: 200, body: { adoptable: rows } });
const hookPath = '/api/v1/webhooks/plex/s3cret';
// Setup with every needed step done, for the webhook step's tests.
const ready = {
	servers: [{ ...server, connectionId: 'c1' }],
	libraries: [library],
	home: [status()],
	models: new ModelSettings([ollama], picked)
};

describe('SetupFlow', () => {
	it('starts on connecting a server, then waits for Continue and the admin to pick its libraries', async () => {
		const listed = {
			...library,
			enabled: false,
			itemCount: 0,
			syncedAt: null,
			syncState: 'never' as const
		};
		stubApi({
			...presets,
			'POST /api/v1/servers/pms-1/connect': connected,
			'GET /api/v1/libraries': [
				libraries({ libraries: [], syncs: [{ connectionId: 'c1', job: job('running') }] }),
				libraries({ libraries: [listed], syncs: [] })
			],
			'GET /api/v1/home': home()
		});
		renderFlow();
		expect(screen.getByText('0 of 4 steps done')).toBeInTheDocument();
		expect(isOpen('Connect your Plex server')).toBe(true);
		const connect = within(step('Connect your Plex server'));
		expect(connect.getByRole('button', { name: 'Continue' })).toBeDisabled();
		expect(connect.getByText('Connect a server to continue.')).toBeInTheDocument();

		await fireEvent.click(connect.getByRole('button', { name: 'Connect' }));
		// Connecting finishes the step, but it stays open until the admin continues.
		await waitFor(() => expect(connect.getByRole('button', { name: 'Continue' })).toBeEnabled());
		expect(isOpen('Connect your Plex server')).toBe(true);
		expect(isOpen(pick)).toBe(false);
		expect(connect.queryByText('Connect a server to continue.')).toBeNull();
		await fireEvent.click(connect.getByRole('button', { name: 'Continue' }));
		expect(isOpen(pick)).toBe(true);
		expect(header('Connect your Plex server')).toHaveTextContent('Connected to Basement.');
		FakeEventSource.last!.send('job', job('succeeded'));

		// The sync listed the library off; the step stays open until the admin confirms.
		const toggle = await within(step(pick)).findByRole('switch', { name: 'Organize Movies' });
		expect(toggle).toHaveAttribute('aria-checked', 'false');
		expect(isOpen(pick)).toBe(true);
		expect(screen.getByText('1 of 4 steps done')).toBeInTheDocument();
		expect(
			within(step(pick)).getByRole('button', { name: 'Continue with 0 libraries' })
		).toBeDisabled();
		expect(screen.queryByRole('region', { name: "What's next" })).toBeNull();
	});

	it('turns on the picked libraries only when the admin continues', async () => {
		const off = { ...library, enabled: false, syncedAt: null, syncState: 'never' as const };
		const kids = { ...off, id: 'l2', title: 'Kids' };
		const seen = stubApi({
			...presets,
			'PUT /api/v1/admin/libraries/l1': { status: 200, body: { ...off, enabled: true } },
			'GET /api/v1/libraries': libraries({
				libraries: [{ ...off, enabled: true }, kids],
				syncs: []
			}),
			'GET /api/v1/home': home()
		});
		renderFlow({ servers: [{ ...server, connectionId: 'c1' }], libraries: [off, kids] });
		expect(isOpen(pick)).toBe(true);
		const toggle = within(step(pick)).getByRole('switch', { name: 'Organize Movies' });
		expect(toggle).toHaveAttribute('aria-checked', 'false');

		// Picking changes nothing in the API yet.
		await fireEvent.click(toggle);
		expect(toggle).toHaveAttribute('aria-checked', 'true');
		expect(seen.filter((r) => r.method === 'PUT')).toHaveLength(0);
		expect(isOpen(pick)).toBe(true);

		await fireEvent.click(
			within(step(pick)).getByRole('button', { name: 'Continue with 1 library' })
		);

		await waitFor(() => expect(isOpen('Choose an AI model')).toBe(true));
		const puts = seen.filter((r) => r.method === 'PUT');
		expect(puts.map((r) => new URL(r.url, 'http://localhost').pathname)).toEqual([
			'/api/v1/admin/libraries/l1'
		]);
		expect(await puts[0].json()).toEqual({ enabled: true });
		expect(header(pick)).toHaveTextContent('Organizing Movies.');
	});

	it('still says so when a later picked library fails to turn on', async () => {
		toasts.length = 0;
		const off = { ...library, enabled: false, syncedAt: null, syncState: 'never' as const };
		const kids = { ...off, id: 'l2', title: 'Kids' };
		stubApi({
			...presets,
			'PUT /api/v1/admin/libraries/l1': { status: 200, body: { ...off, enabled: true } },
			'PUT /api/v1/admin/libraries/l2': {
				status: 502,
				body: { title: 'Bad Gateway', status: 502, detail: 'Plex did not answer.' }
			},
			'GET /api/v1/libraries': libraries({
				libraries: [{ ...off, enabled: true }, kids],
				syncs: []
			}),
			'GET /api/v1/home': home()
		});
		renderFlow({ servers: [{ ...server, connectionId: 'c1' }], libraries: [off, kids] });
		await fireEvent.click(within(step(pick)).getByRole('switch', { name: 'Organize Movies' }));
		await fireEvent.click(within(step(pick)).getByRole('switch', { name: 'Organize Kids' }));
		await fireEvent.click(
			within(step(pick)).getByRole('button', { name: 'Continue with 2 libraries' })
		);

		// Movies turned on, so the step counts as done and swaps to the plain
		// switches; the failure for Kids must still reach the admin.
		await waitFor(() =>
			expect(toasts.map((t) => t.message)).toEqual(['Kids stayed off. Plex did not answer.'])
		);
		expect(isOpen(pick)).toBe(true);
		expect(within(step(pick)).getByRole('switch', { name: 'Organize Kids' })).toHaveAttribute(
			'aria-checked',
			'false'
		);
	});

	it('says the search index already has the built-in model', () => {
		stubApi({
			...presets,
			'GET /api/v1/admin/model-providers/p9/models': {
				status: 200,
				body: { listable: true, models: ['granite-embedding-small-english-r2'] }
			}
		});
		const builtin: Provider = {
			...ollama,
			id: 'p9',
			type: 'builtin',
			name: 'Built-in (Granite small r2)',
			baseUrl: '',
			roles: ['embed']
		};
		const roles = unset.map((r) =>
			r.role === 'embed'
				? { ...r, providerId: 'p9', model: 'granite-embedding-small-english-r2' }
				: r
		);
		renderFlow({
			servers: [{ ...server, connectionId: 'c1' }],
			libraries: [library],
			home: [status()],
			models: new ModelSettings([builtin], roles)
		});
		const models = within(step('Choose an AI model'));
		expect(
			models.getByText(
				'The search index already uses the built-in embedding model, which runs inside Mithrandir.'
			)
		).toBeInTheDocument();
		// The built-in model is not where chat runs, so adding one is still the first step.
		expect(models.getByRole('button', { name: 'Add a provider' })).toBeInTheDocument();
	});

	it('finishes once every job has a model', async () => {
		stubApi({
			...presets,
			'GET /api/v1/admin/model-providers/p1/models': {
				status: 200,
				body: { listable: true, models: ['llama3', 'nomic-embed-text'] }
			},
			'PUT /api/v1/admin/model-roles/chat': { status: 204 },
			'PUT /api/v1/admin/model-roles/categorize': { status: 204 },
			'PUT /api/v1/admin/model-roles/embed': { status: 204 },
			// Each picked job's model is checked by itself.
			'POST /api/v1/admin/model-providers/p1/test': {
				status: 200,
				body: { model: 'llama3', tools: { ok: true }, structuredOutput: { ok: true } }
			},
			'GET /api/v1/outputs/adoptable': adoptable()
		});
		renderFlow({
			servers: [{ ...server, connectionId: 'c1' }],
			libraries: [library],
			home: [status()],
			models: new ModelSettings([ollama], unset)
		});
		const models = within(step('Choose an AI model'));
		expect(models.getByRole('listitem')).toHaveTextContent('Home Ollama');
		expect(models.getByRole('button', { name: 'Continue' })).toBeDisabled();
		expect(
			models.getByText(
				'Pick a provider and a model for Chat, Auto-categorize and Search index to continue.'
			)
		).toBeInTheDocument();

		for (const [role, model] of [
			['Chat', 'llama3'],
			['Auto-categorize', 'llama3'],
			['Search index', 'nomic-embed-text']
		]) {
			const form = within(models.getByRole('form', { name: `${role} job` }));
			await pickOption(form.getByRole('combobox', { name: 'Provider' }), 'Home Ollama');
			await pickOption(await form.findByRole('combobox', { name: 'Model' }), model);
		}

		expect(await screen.findByRole('heading', { name: "You're all set" })).toBeInTheDocument();
		expect(screen.getByText('4 of 4 steps done')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: /Invite the people/ })).toHaveAttribute(
			'href',
			'/settings/people'
		);
		// Picking the last model does not move on: every job stays in view
		// until the admin presses Continue.
		expect(isOpen('Choose an AI model')).toBe(true);
		expect(models.getByRole('form', { name: 'Search index job' })).toBeInTheDocument();
		// Continue offers what was made in Plex before First look.
		await fireEvent.click(models.getByRole('button', { name: 'Continue' }));
		expect(isOpen(adoptStep)).toBe(true);
		expect(isOpen('Choose an AI model')).toBe(false);
	});

	it('keeps the models step open while a picked model fails its check', async () => {
		const rejected = 'Home Ollama rejected the API key. Check it in the provider.';
		const seen = stubApi({
			...presets,
			'GET /api/v1/admin/model-providers/p1/models': {
				status: 200,
				body: { listable: true, models: ['llama3'] }
			},
			'POST /api/v1/admin/model-providers/p1/test': {
				status: 200,
				body: {
					model: 'llama3',
					tools: { ok: false, kind: 'auth', error: rejected },
					structuredOutput: { ok: false, kind: 'auth', error: rejected }
				}
			}
		});
		renderFlow({
			servers: [{ ...server, connectionId: 'c1' }],
			libraries: [library],
			home: [status()],
			models: new ModelSettings([ollama], picked)
		});
		await fireEvent.click(header('Choose an AI model'));
		const models = within(step('Choose an AI model'));
		await waitFor(() =>
			expect(
				models.getByText(`Chat and Auto-categorize aren't working: ${rejected}`)
			).toBeInTheDocument()
		);
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(2);
		expect(models.getByRole('button', { name: 'Continue' })).toBeDisabled();
		expect(models.getByRole('alert')).toHaveTextContent(rejected);
		expect(models.getByRole('button', { name: 'Edit provider' })).toBeInTheDocument();
		expect(screen.getByText('3 of 4 steps done')).toBeInTheDocument();
	});

	it('follows indexing; a ticked library gets suggestions as First look moves on', async () => {
		const seen = stubApi({
			...presets,
			'GET /api/v1/libraries/l1/categorize': {
				status: 200,
				body: {
					available: true,
					judged: 0,
					kept: 0,
					judgedBefore: 0,
					remaining: 25,
					estimate: { groups: 25, tokensLow: 9000, tokensHigh: 30000, costLow: 0.05, costHigh: 0.2 }
				}
			},
			'POST /api/v1/libraries/l1/categorize': {
				status: 202,
				body: { job: { ...job('queued'), type: 'proposals.categorize' }, started: true }
			},
			'GET /api/v1/libraries': libraries({ libraries: [library], syncs: [] }),
			'GET /api/v1/home': [
				home(status({ jobs: [{ ...job('running'), id: 'c9', type: 'proposals.categorize' }] })),
				home(status())
			],
			'GET /api/v1/admin/plex-webhook': { status: 200, body: { path: hookPath, lastEventAt: null } }
		});
		renderFlow({
			servers: [{ ...server, connectionId: 'c1' }],
			libraries: [library],
			home: [status({ lastCategorize: undefined, stagedProposals: 0 })],
			models: new ModelSettings([ollama], picked),
			webhook: { path: hookPath, lastEventAt: null }
		});
		// Every step is done, so none opens by itself.
		expect(isOpen('First look')).toBe(false);
		await fireEvent.click(header('First look'));
		const look = within(step('First look'));
		// One server: no server names.
		expect(look.queryByRole('heading', { name: /Basement/ })).toBeNull();
		expect(look.getByRole('status', { name: 'Movies status' })).toHaveTextContent(
			'20 movies · ready for chat'
		);
		expect(look.queryByRole('button', { name: 'Not now' })).toBeNull();
		// Nothing ran on its own: the box starts unticked and the step is done without it.
		const box = look.getByRole('checkbox', { name: 'Suggest collections for Movies' });
		expect(box).not.toBeChecked();
		expect(await look.findByText('up to about $0.20')).toBeVisible();
		expect(look.getByText('No suggestions for now.')).toBeVisible();
		expect(look.getByRole('button', { name: 'Continue' })).toBeEnabled();
		expect(screen.getByText('4 of 4 steps done')).toBeInTheDocument();

		await fireEvent.click(box);
		expect(look.getByText('Suggestions for 1 library will wait for you in Review.')).toBeVisible();
		expect(
			look.getByText(
				'Your categorize model is a paid cloud model: up to about $0.20 in all. Nothing changes in Plex until you approve.'
			)
		).toBeVisible();
		await fireEvent.click(look.getByRole('button', { name: 'Suggest collections and continue' }));

		// The run starts and First look moves on to the next step.
		await waitFor(() => expect(isOpen(webhookStep)).toBe(true));
		expect(seen.map((r) => `${r.method} ${new URL(r.url, 'http://localhost').pathname}`)).toContain(
			'POST /api/v1/libraries/l1/categorize'
		);
		await fireEvent.click(header('First look'));
		const row = within(step('First look')).getByRole('status', { name: 'Movies status' });
		expect(row).toHaveTextContent('Looking for collections…');
		expect(within(step('First look')).queryByRole('checkbox')).toBeNull();

		FakeEventSource.last!.send('job', {
			...job('succeeded'),
			id: 'c9',
			type: 'proposals.categorize'
		});
		await waitFor(() => expect(row).toHaveTextContent('20 movies · 2 proposals waiting in Review'));
	});

	it('groups libraries by server when there are several, and only the owner can tick', async () => {
		const anime = { ...library, id: 'l2', title: 'Anime Movies' };
		const shared = {
			...library,
			id: 'l3',
			connectionId: 'c2',
			serverName: 'JVision',
			itemCount: 4397
		};
		const idle = {
			status: 200,
			body: { available: true, judged: 0, kept: 0, judgedBefore: 0, remaining: 3 }
		};
		const seen = stubApi({
			...presets,
			'GET /api/v1/libraries/l1/categorize': idle,
			'GET /api/v1/libraries/l2/categorize': idle,
			'POST /api/v1/libraries/l1/categorize': {
				status: 202,
				body: { job: job('queued'), started: true }
			},
			'POST /api/v1/libraries/l2/categorize': {
				status: 409,
				body: { title: 'Conflict', status: 409, detail: 'No categorize model is picked.' }
			},
			'GET /api/v1/libraries': libraries({ libraries: [library, anime, shared], syncs: [] }),
			'GET /api/v1/home': home(status({ lastCategorize: undefined }))
		});
		const fresh = { lastCategorize: undefined, stagedProposals: 0 };
		renderFlow({
			servers: [
				{
					...server,
					name: 'JVision',
					machineIdentifier: 'pms-2',
					role: 'shared',
					connectionId: 'c2'
				},
				{ ...server, connectionId: 'c1' }
			],
			libraries: [shared, library, anime],
			home: [status({ ...shared, ...fresh }), status(fresh), status({ ...anime, ...fresh })],
			models: new ModelSettings([ollama], picked)
		});
		await fireEvent.click(header('First look'));
		const look = within(step('First look'));
		// The server the user owns comes first, then the shared one.
		const groups = look.getAllByRole('region').map((r) => r.getAttribute('aria-label'));
		expect(groups).toEqual(['Basement', 'JVision']);
		expect(look.getByRole('heading', { name: 'Basement Your server' })).toBeVisible();
		expect(look.getByRole('heading', { name: 'JVision Shared with you' })).toBeVisible();
		const jvision = within(look.getByRole('region', { name: 'JVision' }));
		expect(jvision.queryByRole('checkbox')).toBeNull();
		expect(jvision.getByText("Only JVision's owner can add collections")).toBeVisible();
		expect(jvision.getByRole('status', { name: 'Movies status' })).toHaveTextContent(
			'4,397 movies · ready for chat'
		);

		await fireEvent.click(
			look.getByRole('checkbox', { name: 'Suggest collections for Movies on Basement' })
		);
		await fireEvent.click(
			look.getByRole('checkbox', { name: 'Suggest collections for Anime Movies on Basement' })
		);
		expect(
			look.getByText('Suggestions for 2 libraries will wait for you in Review.')
		).toBeVisible();
		await fireEvent.click(look.getByRole('button', { name: 'Suggest collections and continue' }));

		// A run that will not start says why and keeps the step open.
		expect(await look.findByText('No categorize model is picked.')).toBeVisible();
		expect(isOpen('First look')).toBe(true);
		expect(
			seen
				.filter((r) => r.method === 'POST')
				.map((r) => new URL(r.url, 'http://localhost').pathname)
		).toEqual(['/api/v1/libraries/l1/categorize', '/api/v1/libraries/l2/categorize']);
	});

	it('gives a member no library or model step and no invitations', async () => {
		stubApi({ ...presets, 'GET /api/v1/outputs/adoptable': adoptable() });
		renderFlow({
			servers: [{ ...server, connectionId: 'c1' }],
			libraries: [library],
			home: [status({ lastCategorize: undefined })],
			models: null
		});
		expect(screen.queryByRole('region', { name: pick })).toBeNull();
		expect(screen.queryByRole('region', { name: 'Choose an AI model' })).toBeNull();
		expect(screen.getByText('2 of 2 steps done')).toBeInTheDocument();
		expect(screen.getByRole('heading', { name: "You're all set" })).toBeInTheDocument();
		expect(screen.queryByRole('link', { name: /Invite the people/ })).toBeNull();
		// The webhook is instance-wide, so a member has no webhook step, and
		// First look is their last step, with no Continue of its own.
		expect(screen.queryByRole('region', { name: webhookStep })).toBeNull();
		await fireEvent.click(header(adoptStep));
		const adopt = within(step(adoptStep));
		expect(
			await adopt.findByText('You have no collections or playlists in Plex to adopt.')
		).toBeInTheDocument();
		await fireEvent.click(adopt.getByRole('button', { name: 'Continue' }));
		expect(isOpen(adoptStep)).toBe(false);
		expect(header(adoptStep)).toHaveTextContent('Nothing left to adopt.');
		expect(isOpen('First look')).toBe(true);
		expect(within(step('First look')).queryByRole('button', { name: 'Continue' })).toBeNull();
	});

	it('offers what was made in Plex as an optional step before First look', async () => {
		const westerns = {
			libraryId: 'l1',
			libraryTitle: 'Movies',
			mediaType: 'movie',
			kind: 'collection' as const,
			ratingKey: '70',
			title: 'Westerns',
			itemCount: 2,
			posters: []
		};
		stubApi({ ...presets, 'GET /api/v1/outputs/adoptable': adoptable(westerns) });
		renderFlow({ ...ready, adoptable: [westerns], webhook: { path: hookPath, lastEventAt: null } });
		expect(header(adoptStep)).toHaveTextContent('Optional');
		// Not done, yet setup is: it neither counts nor opens by itself once
		// every needed step is done.
		expect(isOpen(adoptStep)).toBe(false);
		expect(screen.getByText('4 of 4 steps done')).toBeInTheDocument();
		const steps = screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'));
		expect(steps.indexOf(adoptStep)).toBe(steps.indexOf('First look') - 1);
	});

	it('opens the adopt step before First look while the library still indexes', async () => {
		const westerns = {
			libraryId: 'l1',
			libraryTitle: 'Movies',
			mediaType: 'movie',
			kind: 'collection' as const,
			ratingKey: '70',
			title: 'Westerns',
			itemCount: 2,
			posters: []
		};
		stubApi({ ...presets, 'GET /api/v1/outputs/adoptable': adoptable(westerns) });
		const indexing = status({ jobs: [{ ...job('running'), type: 'index.library' }] });
		renderFlow({ ...ready, home: [indexing], adoptable: [westerns] });
		// Synced, so the list is in; First look still waits for the index, and
		// adopting comes first so a first auto-categorize run sees these.
		expect(isOpen(adoptStep)).toBe(true);
		expect(screen.getByText('3 of 4 steps done')).toBeInTheDocument();
		const adopt = within(step(adoptStep));
		expect(adopt.getByRole('checkbox', { name: 'Select everything in Movies' })).toBeChecked();
		// It moves on with its own buttons, not setup's Continue.
		expect(adopt.queryByRole('button', { name: 'Continue' })).toBeNull();
		await fireEvent.click(adopt.getByRole('button', { name: 'Skip' }));
		expect(isOpen('First look')).toBe(true);
		expect(header(adoptStep)).toHaveTextContent('You can adopt the rest from Collections.');
	});

	it('shows a failed sync and starts it again', async () => {
		const seen = stubApi({
			...presets,
			'POST /api/v1/connections/c1/sync': {
				status: 202,
				body: { job: job('queued'), started: true }
			},
			'GET /api/v1/libraries': libraries({ libraries: [], syncs: [] }),
			'GET /api/v1/home': home()
		});
		renderFlow({ servers: [{ ...server, connectionId: 'c1' }] });
		FakeEventSource.last!.send('job', job('failed', 'Plex did not answer'));

		const alert = await within(step(pick)).findByRole('alert');
		expect(alert).toHaveTextContent('Plex did not answer');
		await fireEvent.click(within(alert).getByRole('button', { name: 'Try again' }));

		await waitFor(() =>
			expect(
				seen.map((r) => `${r.method} ${new URL(r.url, 'http://localhost').pathname}`)
			).toContain('POST /api/v1/connections/c1/sync')
		);
		await waitFor(() => expect(within(step(pick)).queryByRole('alert')).toBeNull());
	});

	it('opens a finished step again when its header is clicked', async () => {
		stubApi({ ...presets });
		renderFlow({ servers: [{ ...server, connectionId: 'c1' }], libraries: [library] });
		expect(isOpen('Connect your Plex server')).toBe(false);
		await fireEvent.click(header('Connect your Plex server'));
		expect(isOpen('Connect your Plex server')).toBe(true);
		expect(isOpen('Choose an AI model')).toBe(false);
	});

	it('offers the Plex webhook to admins as an optional last step that never counts against them', () => {
		stubApi({ ...presets });
		renderFlow({ ...ready, webhook: { path: hookPath, lastEventAt: null } });
		expect(screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'))).toContain(
			webhookStep
		);
		expect(header(webhookStep)).toHaveTextContent('Optional');
		// Not done, yet setup is: it neither counts nor opens by itself.
		expect(isOpen(webhookStep)).toBe(false);
		expect(screen.getByText('4 of 4 steps done')).toBeInTheDocument();
		expect(screen.getByRole('heading', { name: "You're all set" })).toBeInTheDocument();
	});

	it('makes a webhook URL, copies it, and waits until Plex sends an event', async () => {
		vi.useFakeTimers({ shouldAdvanceTime: true });
		const writeText = vi.fn().mockResolvedValue(undefined);
		Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
		const seen = stubApi({
			...presets,
			'POST /api/v1/admin/plex-webhook/rotate': {
				status: 200,
				body: { path: hookPath, lastEventAt: null }
			},
			'GET /api/v1/admin/plex-webhook': [
				{ status: 200, body: { path: hookPath, lastEventAt: null } },
				{ status: 200, body: { path: hookPath, lastEventAt: '2026-11-30T02:40:00Z' } }
			],
			'GET /api/v1/outputs/adoptable': adoptable()
		});
		renderFlow({ ...ready, webhook: { path: null, lastEventAt: null }, adoptable: [] });
		await fireEvent.click(header('First look'));
		await fireEvent.click(within(step('First look')).getByRole('button', { name: 'Continue' }));
		expect(isOpen(webhookStep)).toBe(true);
		const hook = within(step(webhookStep));
		expect(hook.getByText(/needs Plex Pass/)).toBeInTheDocument();

		// With no URL yet, opening the step makes one.
		expect(await hook.findByTestId('webhook-url')).toHaveTextContent(location.origin + hookPath);
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1);
		await fireEvent.click(hook.getByRole('button', { name: 'Copy' }));
		expect(writeText).toHaveBeenCalledWith(location.origin + hookPath);
		expect(hook.getByText(/Settings › Webhooks/)).toBeInTheDocument();
		expect(hook.getByText(/open Network under your server, tick Webhooks/)).toBeInTheDocument();
		expect(hook.getByRole('link', { name: 'Settings › Plex servers' })).toHaveAttribute(
			'href',
			'/settings/servers'
		);

		const check = hook.getByRole('status', { name: 'Webhook check' });
		expect(check).toHaveTextContent('Waiting for Plex…');
		expect(hook.getByRole('button', { name: 'Skip for now' })).toBeInTheDocument();
		await vi.advanceTimersByTimeAsync(5000);
		expect(check).toHaveTextContent('Waiting for Plex…');
		await vi.advanceTimersByTimeAsync(5000);
		await waitFor(() => expect(check).toHaveTextContent('Plex is connected'));
		expect(header(webhookStep)).toHaveTextContent('Done');
		expect(screen.getByText('4 of 4 steps done')).toBeInTheDocument();

		// Connected, the check stops asking.
		const asked = () => seen.filter((r) => r.method === 'GET').length;
		const before = asked();
		await vi.advanceTimersByTimeAsync(15000);
		expect(asked()).toBe(before);

		await fireEvent.click(hook.getByRole('button', { name: 'Done' }));
		expect(goto).toHaveBeenCalledWith('/');
	});

	it('finishes setup when the admin skips the webhook step', async () => {
		stubApi({
			...presets,
			'GET /api/v1/admin/plex-webhook': { status: 200, body: { path: hookPath, lastEventAt: null } }
		});
		renderFlow({ ...ready, webhook: { path: hookPath, lastEventAt: null } });
		await fireEvent.click(header(webhookStep));
		const hook = within(step(webhookStep));
		expect(hook.getByTestId('webhook-url')).toHaveTextContent(location.origin + hookPath);

		await fireEvent.click(hook.getByRole('button', { name: 'Skip for now' }));

		expect(goto).toHaveBeenCalledWith('/');
	});
});
