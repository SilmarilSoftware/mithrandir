import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it } from 'vitest';
import { setSession } from '$lib/session.svelte';
import { stubApi } from '$lib/testing/fetch';
import ModelAdmin from './ModelAdmin.svelte';
import type { Provider, Role } from './settings.svelte';

const caps = { tools: true, jsonSchema: false, streaming: false, contextTokens: 0 };
const ollama: Provider = {
	id: 'p1',
	type: 'ollama',
	name: 'Home Ollama',
	baseUrl: 'http://ollama:11434',
	apiKeySet: false,
	capabilities: caps,
	monthlyTokenCap: 0,
	createdAt: '2026-11-24T10:00:00Z',
	updatedAt: '2026-11-24T10:00:00Z'
};
const claude: Provider = {
	...ollama,
	id: 'p2',
	type: 'anthropic',
	name: 'Claude',
	baseUrl: '',
	apiKeySet: true
};
const roles: Role[] = [
	{ role: 'chat', providerId: 'p2', model: 'claude-sonnet' },
	{ role: 'categorize', providerId: null, model: null },
	{ role: 'embed', providerId: 'p1', model: 'nomic-embed-text' }
];
const models = { status: 200, body: { listable: true, models: ['llama3', 'nomic-embed-text'] } };
const listing = {
	'GET /api/v1/admin/model-providers/p1/models': models,
	'GET /api/v1/admin/model-providers/p2/models': models
};
const json = async (r: Request) => JSON.parse(await r.text());

beforeEach(() =>
	setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok')
);

const renderPage = (providers = [ollama, claude]) => render(ModelAdmin, { providers, roles });
const row = (name: string) => within(screen.getByRole('listitem', { name }));
const dialog = () => within(screen.getByRole('dialog'));

describe('ModelAdmin', () => {
	it('says plainly what a cloud provider receives', () => {
		stubApi({ ...listing });
		renderPage();
		expect(screen.getByRole('note')).toHaveTextContent(
			'receives your movie titles, summaries and chat text'
		);
	});

	it('notes the context window categorization needs', () => {
		stubApi({ ...listing });
		renderPage();
		expect(
			screen.getByText(/Categorize works with models that have a 4k-token context window/)
		).toHaveTextContent('judges better with about 6k to 8k');
	});

	it('lists providers and shows only whether a key is stored', () => {
		stubApi({ ...listing });
		renderPage();
		expect(row('Home Ollama').getByText('Ollama')).toBeInTheDocument();
		expect(row('Home Ollama').queryByText('Key stored')).toBeNull();
		expect(row('Claude').getByText('Key stored')).toBeInTheDocument();
	});

	it('adds a provider', async () => {
		const seen = stubApi({
			...listing,
			...listing,
			'POST /api/v1/admin/model-providers': {
				status: 201,
				body: { ...ollama, id: 'p3', name: 'Lab' }
			}
		});
		renderPage([]);
		expect(screen.getByText('No providers yet')).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Add provider' }));
		await fireEvent.input(dialog().getByLabelText('Name'), { target: { value: 'Lab' } });
		await fireEvent.input(dialog().getByLabelText(/Base URL/), {
			target: { value: 'http://lab:11434' }
		});
		await fireEvent.input(dialog().getByLabelText(/API key/), { target: { value: 'sk-1' } });
		await fireEvent.input(dialog().getByLabelText(/Context window/), {
			target: { value: '8192' }
		});
		await fireEvent.click(dialog().getByRole('button', { name: 'Save provider' }));

		expect(await screen.findByRole('listitem', { name: 'Lab' })).toBeInTheDocument();
		expect(await json(seen.find((r) => r.method === 'POST')!)).toMatchObject({
			type: 'ollama',
			name: 'Lab',
			baseUrl: 'http://lab:11434',
			apiKey: 'sk-1',
			capabilities: { contextTokens: 8192 }
		});
		expect(seen.find((r) => r.method === 'POST')!.headers.get('X-CSRF-Token')).toBe('tok');
	});

	it('edits a provider without sending a key unless one is typed', async () => {
		const seen = stubApi({
			...listing,
			...listing,
			'PUT /api/v1/admin/model-providers/p2': { status: 200, body: { ...claude, name: 'Claude 2' } }
		});
		renderPage();

		await fireEvent.click(row('Claude').getByRole('button', { name: 'Edit' }));
		const key = dialog().getByLabelText(/API key/);
		expect(key).toHaveValue('');
		expect(dialog().getByText('A key is stored. Leave empty to keep it.')).toBeInTheDocument();
		await fireEvent.input(dialog().getByLabelText('Name'), { target: { value: 'Claude 2' } });
		await fireEvent.click(dialog().getByRole('button', { name: 'Save provider' }));

		expect(await screen.findByRole('listitem', { name: 'Claude 2' })).toBeInTheDocument();
		expect(await json(seen.find((r) => r.method === 'PUT')!)).not.toHaveProperty('apiKey');
	});

	it('removes a stored key with an empty key', async () => {
		const seen = stubApi({
			...listing,
			...listing,
			'PUT /api/v1/admin/model-providers/p2': { status: 200, body: { ...claude, apiKeySet: false } }
		});
		renderPage();

		await fireEvent.click(row('Claude').getByRole('button', { name: 'Edit' }));
		await fireEvent.click(dialog().getByLabelText('Remove the stored key'));
		await fireEvent.click(dialog().getByRole('button', { name: 'Save provider' }));

		await screen.findByRole('listitem', { name: 'Claude' });
		expect(await json(seen.find((r) => r.method === 'PUT')!)).toMatchObject({ apiKey: '' });
	});

	it('runs a test and shows which capabilities passed', async () => {
		stubApi({
			...listing,
			...listing,
			'POST /api/v1/admin/model-providers/p1/test': {
				status: 200,
				body: {
					model: 'llama3',
					tools: { ok: true },
					structuredOutput: { ok: false, error: 'schema ignored' }
				}
			}
		});
		renderPage();

		await fireEvent.click(row('Home Ollama').getByRole('button', { name: 'Test' }));
		await fireEvent.input(dialog().getByLabelText('Model'), { target: { value: 'llama3' } });
		await fireEvent.click(dialog().getByRole('button', { name: 'Run test' }));

		const results = within(await screen.findByRole('list', { name: 'Test results' }));
		expect(
			within(results.getByRole('listitem', { name: 'Tool call' })).getByText('Passed')
		).toBeInTheDocument();
		const schema = within(results.getByRole('listitem', { name: 'Structured output' }));
		expect(schema.getByText('Failed')).toBeInTheDocument();
		expect(schema.getByText('schema ignored')).toBeInTheDocument();
	});

	it('deletes a provider after a second click and reports a refusal', async () => {
		const seen = stubApi({
			...listing,
			...listing,
			'DELETE /api/v1/admin/model-providers/p2': {
				status: 409,
				body: { detail: 'Claude is used by the chat role.' }
			},
			'DELETE /api/v1/admin/model-providers/p1': { status: 204 }
		});
		renderPage();

		await fireEvent.click(row('Claude').getByRole('button', { name: 'Delete' }));
		expect(seen.filter((r) => r.method === 'DELETE')).toHaveLength(0);
		await fireEvent.click(row('Claude').getByRole('button', { name: 'Delete for good' }));
		expect(screen.getByRole('listitem', { name: 'Claude' })).toBeInTheDocument();

		await fireEvent.click(row('Home Ollama').getByRole('button', { name: 'Delete' }));
		await fireEvent.click(row('Home Ollama').getByRole('button', { name: 'Delete for good' }));
		await expect.poll(() => screen.queryByRole('listitem', { name: 'Home Ollama' })).toBeNull();
	});

	it('assigns a provider and model to a role', async () => {
		const seen = stubApi({
			...listing,
			...listing,
			'PUT /api/v1/admin/model-roles/categorize': { status: 204 }
		});
		renderPage();

		const form = within(screen.getByRole('form', { name: 'Categorize role' }));
		await fireEvent.change(form.getByLabelText('Provider'), { target: { value: 'p1' } });
		await fireEvent.input(form.getByLabelText('Model'), { target: { value: 'llama3' } });
		await fireEvent.click(form.getByRole('button', { name: 'Save' }));

		await expect.poll(() => seen.some((r) => r.method === 'PUT')).toBe(true);
		expect(await json(seen.find((r) => r.method === 'PUT')!)).toEqual({
			providerId: 'p1',
			model: 'llama3'
		});
		expect(
			within(screen.getByRole('form', { name: 'Chat role' })).getByLabelText('Model')
		).toHaveValue('claude-sonnet');
	});
});
