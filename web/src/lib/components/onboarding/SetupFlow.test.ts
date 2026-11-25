import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ModelSettings, type Provider, type Role } from '$lib/components/models/settings.svelte';
import { SetupFlow } from '$lib/onboarding/flow.svelte';
import { setSession } from '$lib/session.svelte';
import { FakeEventSource } from '$lib/testing/eventsource';
import { stubApi, type Reply } from '$lib/testing/fetch';
import SetupFlowView from './SetupFlow.svelte';

const server = {
	machineIdentifier: 'pms-1',
	name: 'Basement',
	role: 'owner' as const,
	connectionId: null as string | null
};
const library = {
	id: 'l1',
	connectionId: 'c1',
	serverName: 'Basement',
	title: 'Movies',
	mediaType: 'movie',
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

beforeEach(() => {
	setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok');
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => vi.unstubAllGlobals());

function renderFlow(init: Partial<ConstructorParameters<typeof SetupFlow>[0]> = {}) {
	const flow = new SetupFlow({
		servers: [{ ...server }],
		serverFailure: '',
		libraries: [],
		syncs: [],
		models: new ModelSettings([], unset),
		...init
	});
	render(SetupFlowView, { flow });
	return flow;
}

const step = (name: string) => screen.getByRole('region', { name });
const header = (name: string) => within(step(name)).getByRole('button', { name: new RegExp(name) });
const isOpen = (name: string) => header(name).getAttribute('aria-expanded') === 'true';

describe('SetupFlow', () => {
	it('starts on connecting a server, then follows the sync to the model step', async () => {
		stubApi({
			'POST /api/v1/servers/pms-1/connect': connected,
			'GET /api/v1/libraries': [
				libraries({
					libraries: [{ ...library, syncedAt: null, syncState: 'syncing' }],
					syncs: [{ connectionId: 'c1', job: job('running') }]
				}),
				libraries({ libraries: [library], syncs: [] })
			]
		});
		renderFlow();
		expect(screen.getByText('0 of 3 steps done')).toBeInTheDocument();
		expect(isOpen('Connect your Plex server')).toBe(true);
		expect(isOpen('Sync your movies')).toBe(false);

		await fireEvent.click(
			within(step('Connect your Plex server')).getByRole('button', { name: 'Connect' })
		);

		// Connecting starts a sync, and the next step opens to follow it.
		await waitFor(() => expect(isOpen('Sync your movies')).toBe(true));
		expect(header('Connect your Plex server')).toHaveTextContent('Connected to Basement.');
		expect(await screen.findByText('Syncing: 5 of 20 movies')).toBeInTheDocument();

		FakeEventSource.last!.send('job', job('succeeded'));

		await waitFor(() => expect(isOpen('Choose an AI model')).toBe(true));
		expect(header('Sync your movies')).toHaveTextContent('20 movies in Movies.');
		expect(screen.getByText('2 of 3 steps done')).toBeInTheDocument();
		// The movies are in, so the way onward shows while the model is still open.
		expect(screen.getByRole('region', { name: "What's next" })).toBeInTheDocument();
	});

	it('finishes once every job has a model', async () => {
		stubApi({
			'GET /api/v1/admin/model-providers/p1/models': {
				status: 200,
				body: { listable: true, models: ['llama3', 'nomic-embed-text'] }
			},
			'PUT /api/v1/admin/model-roles/chat': { status: 204 },
			'PUT /api/v1/admin/model-roles/categorize': { status: 204 },
			'PUT /api/v1/admin/model-roles/embed': { status: 204 }
		});
		renderFlow({
			servers: [{ ...server, connectionId: 'c1' }],
			libraries: [library],
			models: new ModelSettings([ollama], unset)
		});
		const models = within(step('Choose an AI model'));
		expect(models.getByRole('listitem')).toHaveTextContent('Home Ollama');

		for (const [role, model] of [
			['Chat', 'llama3'],
			['Categorize', 'llama3'],
			['Embed', 'nomic-embed-text']
		]) {
			const form = within(models.getByRole('form', { name: `${role} role` }));
			await fireEvent.change(form.getByLabelText('Provider'), {
				target: { value: 'p1' }
			});
			await fireEvent.input(form.getByLabelText('Model'), {
				target: { value: model }
			});
			await fireEvent.click(form.getByRole('button', { name: 'Save' }));
		}

		expect(await screen.findByRole('heading', { name: "You're all set" })).toBeInTheDocument();
		expect(screen.getByText('3 of 3 steps done')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: /Invite the people/ })).toHaveAttribute(
			'href',
			'/admin/users'
		);
	});

	it('gives a member no model step and no invitations', () => {
		stubApi({});
		renderFlow({
			servers: [{ ...server, connectionId: 'c1' }],
			libraries: [library],
			models: null
		});
		expect(screen.queryByRole('region', { name: 'Choose an AI model' })).toBeNull();
		expect(screen.getByRole('heading', { name: "You're all set" })).toBeInTheDocument();
		expect(screen.queryByRole('link', { name: /Invite the people/ })).toBeNull();
	});

	it('shows a failed sync and starts it again', async () => {
		const seen = stubApi({
			'POST /api/v1/connections/c1/sync': {
				status: 202,
				body: { job: job('queued'), started: true }
			},
			'GET /api/v1/libraries': libraries({ libraries: [], syncs: [] })
		});
		renderFlow({ servers: [{ ...server, connectionId: 'c1' }] });
		FakeEventSource.last!.send('job', job('failed', 'Plex did not answer'));

		const alert = await within(step('Sync your movies')).findByRole('alert');
		expect(alert).toHaveTextContent('Plex did not answer');
		await fireEvent.click(within(alert).getByRole('button', { name: 'Try again' }));

		await waitFor(() =>
			expect(seen.map((r) => `${r.method} ${new URL(r.url).pathname}`)).toContain(
				'POST /api/v1/connections/c1/sync'
			)
		);
		await waitFor(() => expect(within(step('Sync your movies')).queryByRole('alert')).toBeNull());
	});

	it('opens a finished step again when its header is clicked', async () => {
		stubApi({});
		renderFlow({ servers: [{ ...server, connectionId: 'c1' }], libraries: [library] });
		expect(isOpen('Connect your Plex server')).toBe(false);
		await fireEvent.click(header('Connect your Plex server'));
		expect(isOpen('Connect your Plex server')).toBe(true);
		expect(isOpen('Choose an AI model')).toBe(false);
	});
});
