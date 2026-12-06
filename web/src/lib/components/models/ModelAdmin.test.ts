import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it } from 'vitest';
import { setSession } from '$lib/session.svelte';
import { stubApi } from '$lib/testing/fetch';
import ModelAdmin from './ModelAdmin.svelte';
import { cloudEmbedCost, type Provider, type Role } from './settings.svelte';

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
const preset = {
	authHeader: 'Authorization: Bearer',
	modelList: 'openai',
	keyRequired: true,
	supported: true,
	capabilities: { tools: true, jsonSchema: true, streaming: true, contextTokens: 128000 },
	suggested: {}
};
const tier = (id: string, label: string, contextTokens: number, model: string) => ({
	id,
	label,
	contextTokens,
	suggested: { chat: model, categorize: model, embed: 'embeddinggemma' }
});
const presets = [
	{
		...preset,
		id: 'openai',
		name: 'OpenAI',
		type: 'openai_compatible',
		baseUrl: 'https://api.openai.com/v1'
	},
	{
		...preset,
		id: 'anthropic',
		name: 'Anthropic',
		type: 'anthropic',
		baseUrl: 'https://api.anthropic.com',
		authHeader: 'X-Api-Key',
		modelList: 'anthropic',
		capabilities: { ...preset.capabilities, contextTokens: 200000 },
		suggested: { chat: 'claude-sonnet-5-5', categorize: 'claude-haiku-5-5' }
	},
	{
		...preset,
		id: 'ollama',
		name: 'Ollama',
		type: 'ollama',
		baseUrl: 'http://localhost:11434',
		authHeader: '',
		modelList: 'ollama',
		keyRequired: false,
		capabilities: caps,
		note: 'Change the base URL to wherever Ollama listens.',
		suggested: { embed: 'embeddinggemma' },
		tiers: [
			tier('basic', 'Basic', 4096, 'qwen3:1.7b'),
			tier('standard', 'Standard', 8192, 'qwen3:4b'),
			tier('large', 'Large', 16384, 'qwen3:8b')
		]
	},
	{
		...preset,
		id: 'google',
		name: 'Google Gemini',
		type: 'google',
		baseUrl: 'https://g',
		supported: false
	}
];
const listing = {
	'GET /api/v1/admin/model-providers/p1/models': models,
	'GET /api/v1/admin/model-providers/p2/models': models,
	'GET /api/v1/admin/model-provider-presets': { status: 200, body: { presets } }
};
const json = async (r: Request) => JSON.parse(await r.text());

beforeEach(() =>
	setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok')
);

const renderPage = (providers = [ollama, claude]) => render(ModelAdmin, { providers, roles });
const row = (name: string) => within(screen.getByRole('listitem', { name }));
const dialog = () => within(screen.getByRole('dialog'));
const health = (job: string) => screen.getByRole('status', { name: `${job} health` });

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
		const job = within(screen.getByRole('form', { name: 'Auto-categorize job' }));
		expect(job.getByText(/Needs a 4k-token context window/)).toHaveTextContent(
			'6k to 8k judges better'
		);
	});

	it('leads with one row per job, then the providers', () => {
		stubApi({ ...listing });
		renderPage();
		expect(screen.getAllByRole('heading').map((h) => h.textContent)).toEqual([
			'What each job uses',
			'Chat',
			'Auto-categorize',
			'Search index',
			'Providers'
		]);
		expect(health('Auto-categorize')).toHaveTextContent('No model picked');
		expect(health('Chat')).toHaveTextContent('Not checked yet');
	});

	it('checks whether a job works only when asked', async () => {
		const seen = stubApi({
			...listing,
			'POST /api/v1/admin/model-providers/p2/test': [
				{
					status: 200,
					body: {
						model: 'claude-sonnet',
						tools: { ok: false, error: 'no tool call' },
						structuredOutput: { ok: true }
					}
				},
				{
					status: 200,
					body: { model: 'claude-sonnet', tools: { ok: true }, structuredOutput: { ok: true } }
				}
			]
		});
		renderPage();
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(0);

		const chat = within(screen.getByRole('form', { name: 'Chat job' }));
		await fireEvent.click(chat.getByRole('button', { name: 'Check' }));
		await expect.poll(() => health('Chat').textContent).toContain('Not working: no tool call');
		expect(await json(seen.find((r) => r.method === 'POST')!)).toEqual({
			model: 'claude-sonnet'
		});
		await fireEvent.click(chat.getByRole('button', { name: 'Check again' }));
		await expect.poll(() => health('Chat').textContent).toContain('Working');
	});

	const rejected = 'Claude rejected the API key. Check it in the provider.';
	const failedTest = {
		status: 200,
		body: {
			model: 'claude-sonnet',
			tools: { ok: false, kind: 'auth', error: rejected },
			structuredOutput: { ok: false, kind: 'auth', error: rejected }
		}
	};

	it("says shortly why a job's model fails and links to the provider to fix the key", async () => {
		stubApi({ ...listing, 'POST /api/v1/admin/model-providers/p2/test': failedTest });
		renderPage();
		const chat = within(screen.getByRole('form', { name: 'Chat job' }));
		await fireEvent.click(chat.getByRole('button', { name: 'Check' }));
		await expect.poll(() => health('Chat').textContent).toContain(`Not working: ${rejected}`);
		await fireEvent.click(chat.getByRole('button', { name: 'Edit provider' }));
		expect(await screen.findByRole('dialog', { name: 'Edit Claude' })).toBeInTheDocument();
	});

	it('says a reason every job on a provider shares once', async () => {
		stubApi({ ...listing, 'POST /api/v1/admin/model-providers/p2/test': failedTest });
		const both = roles.map((r) =>
			r.role === 'categorize' ? { ...r, providerId: 'p2', model: 'claude-sonnet' } : r
		);
		render(ModelAdmin, { providers: [ollama, claude], roles: both });
		for (const job of ['Chat', 'Auto-categorize']) {
			const form = within(screen.getByRole('form', { name: `${job} job` }));
			await fireEvent.click(form.getByRole('button', { name: 'Check' }));
		}
		const alert = await screen.findByRole('alert');
		expect(alert).toHaveTextContent(rejected);
		expect(screen.getAllByText(rejected)).toHaveLength(1);
		expect(health('Chat')).toHaveTextContent(/^Not working$/);
		expect(health('Auto-categorize')).toHaveTextContent(/^Not working$/);
		expect(screen.getAllByRole('button', { name: 'Edit provider' })).toHaveLength(1);
		await fireEvent.click(within(alert).getByRole('button', { name: 'Edit provider' }));
		expect(await screen.findByRole('dialog', { name: 'Edit Claude' })).toBeInTheDocument();
	});

	it.each([
		[[{ state: 'ready', itemsEmbedded: 21, itemsTotal: 21 }], '21 of 21 films indexed'],
		[[{ state: 'building', itemsEmbedded: 5, itemsTotal: 21 }], 'Indexing: 5 of 21 films'],
		[
			[
				{ state: 'ready', itemsEmbedded: 3, itemsTotal: 3 },
				{ state: 'failed', itemsEmbedded: 0, itemsTotal: 9 }
			],
			'Indexing failed'
		],
		[[], 'Nothing indexed yet']
	] as const)('shows the search index across libraries: %j', (indexes, want) => {
		stubApi({ ...listing });
		render(ModelAdmin, { providers: [ollama, claude], roles, indexes: [...indexes] });
		expect(health('Search index')).toHaveTextContent(want);
		const embed = within(screen.getByRole('form', { name: 'Search index job' }));
		expect(embed.queryByRole('button', { name: 'Check' })).toBeNull();
	});

	it('lists providers and shows only whether a key is stored', () => {
		stubApi({ ...listing });
		renderPage();
		expect(row('Home Ollama').getByText('Ollama')).toBeInTheDocument();
		expect(row('Home Ollama').queryByText('Key stored')).toBeNull();
		expect(row('Claude').getByText('Key stored')).toBeInTheDocument();
	});

	it('adds a provider from a preset', async () => {
		const seen = stubApi({
			...listing,
			'POST /api/v1/admin/model-providers': {
				status: 201,
				body: { ...ollama, id: 'p3', name: 'Lab' }
			}
		});
		renderPage([]);
		expect(screen.getByText('No providers yet')).toBeInTheDocument();

		await fireEvent.click(screen.getByRole('button', { name: 'Add provider' }));
		expect(dialog().queryByLabelText('Name')).toBeNull();
		const pick = dialog().getByLabelText('Provider');
		await within(pick).findByRole('option', { name: 'Ollama' });
		expect(
			within(pick).getByRole('option', { name: 'Google Gemini (coming later)' })
		).toBeDisabled();
		// Sorted by name, with the placeholder first and the catch-all last.
		expect(
			within(pick)
				.getAllByRole('option')
				.map((o) => o.textContent?.trim())
		).toEqual([
			'Pick where your models run',
			'Anthropic',
			'Google Gemini (coming later)',
			'Ollama',
			'OpenAI',
			'Other OpenAI-compatible server'
		]);
		await fireEvent.change(pick, { target: { value: 'ollama' } });

		expect(dialog().getByLabelText('Name')).toHaveValue('Ollama');
		expect(dialog().getByLabelText(/Base URL/)).toHaveValue('http://localhost:11434');
		expect(dialog().getByText('Optional for local servers.')).toBeInTheDocument();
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

	it('fills in a cloud preset and asks for its key', async () => {
		stubApi({ ...listing });
		renderPage([]);

		await fireEvent.click(screen.getByRole('button', { name: 'Add provider' }));
		const pick = dialog().getByLabelText('Provider');
		await within(pick).findByRole('option', { name: 'Anthropic' });
		await fireEvent.change(pick, { target: { value: 'anthropic' } });

		expect(dialog().getByLabelText('Name')).toHaveValue('Anthropic');
		expect(dialog().getByLabelText(/Base URL/)).toHaveValue('https://api.anthropic.com');
		expect(dialog().getByLabelText(/API key/)).toBeRequired();
		expect(dialog().getByText('Anthropic needs an API key.')).toBeInTheDocument();
		expect(dialog().getByLabelText(/Context window/)).toHaveValue(200000);
		expect(
			dialog().getByText('tool calling, JSON schema output, streaming, 200k context')
		).toBeInTheDocument();

		// Switching host replaces the name it filled in, but not one the admin typed.
		await fireEvent.change(pick, { target: { value: 'openai' } });
		expect(dialog().getByLabelText('Name')).toHaveValue('OpenAI');
		await fireEvent.input(dialog().getByLabelText('Name'), { target: { value: 'Work' } });
		await fireEvent.change(pick, { target: { value: 'anthropic' } });
		expect(dialog().getByLabelText('Name')).toHaveValue('Work');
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
		await expect.poll(() => dialog().getByLabelText('Provider')).toHaveValue('anthropic');
		expect(dialog().getByLabelText(/Base URL/)).toHaveValue('https://api.anthropic.com');
		expect(key).not.toBeRequired();
		expect(dialog().getByText('A key is stored. Leave empty to keep it.')).toBeInTheDocument();
		await fireEvent.input(dialog().getByLabelText('Name'), { target: { value: 'Claude 2' } });
		await fireEvent.click(dialog().getByRole('button', { name: 'Save provider' }));

		expect(await screen.findByRole('listitem', { name: 'Claude 2' })).toBeInTheDocument();
		expect(await json(seen.find((r) => r.method === 'PUT')!)).not.toHaveProperty('apiKey');
	});

	it('asks for the key again when the base URL moves to another host', async () => {
		const seen = stubApi({
			...listing,
			...listing,
			'PUT /api/v1/admin/model-providers/p2': {
				status: 200,
				body: { ...claude, baseUrl: 'https://proxy.example' }
			}
		});
		renderPage();

		await fireEvent.click(row('Claude').getByRole('button', { name: 'Edit' }));
		await expect
			.poll(() => dialog().getByLabelText(/Base URL/))
			.toHaveValue('https://api.anthropic.com');
		const url = dialog().getByLabelText(/Base URL/);
		await fireEvent.input(url, { target: { value: 'https://api.anthropic.com/v1/' } });
		expect(dialog().getByText('A key is stored. Leave empty to keep it.')).toBeInTheDocument();

		await fireEvent.input(url, { target: { value: 'https://proxy.example' } });
		expect(
			dialog().getByText(
				'The base URL points at another host, so the stored key will be removed. Enter the key again.'
			)
		).toBeInTheDocument();
		expect(dialog().getByLabelText(/API key/)).toBeRequired();
		await fireEvent.input(dialog().getByLabelText(/API key/), { target: { value: 'sk-new' } });
		await fireEvent.click(dialog().getByRole('button', { name: 'Save provider' }));

		await expect.poll(() => seen.some((r) => r.method === 'PUT')).toBe(true);
		expect(await json(seen.find((r) => r.method === 'PUT')!)).toMatchObject({
			baseUrl: 'https://proxy.example',
			apiKey: 'sk-new'
		});
	});

	it('removes a stored key with an empty key', async () => {
		const seen = stubApi({
			...listing,
			'PUT /api/v1/admin/model-providers/p1': { status: 200, body: { ...ollama, apiKeySet: false } }
		});
		renderPage([{ ...ollama, apiKeySet: true }, claude]);

		await fireEvent.click(row('Home Ollama').getByRole('button', { name: 'Edit' }));
		await fireEvent.click(dialog().getByLabelText('Remove the stored key'));
		await fireEvent.click(dialog().getByRole('button', { name: 'Save provider' }));

		await expect.poll(() => row('Home Ollama').queryByText('Key stored')).toBeNull();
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
		const model = await dialog().findByRole('combobox', { name: 'Model' });
		await fireEvent.change(model, { target: { value: 'llama3' } });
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

	it('shows a demo’s fixed settings read-only', async () => {
		stubApi({ ...listing });
		render(ModelAdmin, { providers: [ollama], roles, fixed: true });
		expect(screen.getByText(/its model settings are fixed/)).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Add provider' })).toBeNull();
		expect(row('Home Ollama').queryByRole('button', { name: 'Edit' })).toBeNull();
		expect(row('Home Ollama').queryByRole('button', { name: 'Delete' })).toBeNull();
		expect(row('Home Ollama').getByRole('button', { name: 'Test' })).toBeInTheDocument();
		const embed = within(screen.getByRole('form', { name: 'Search index job' }));
		expect(embed.getByRole('combobox', { name: 'Provider' })).toBeDisabled();
		await expect.poll(() => embed.getByRole('combobox', { name: 'Model' })).toBeDisabled();
	});

	it('suggests a model only for a job with none picked, and picks it in one click', async () => {
		const seen = stubApi({
			...listing,
			'PUT /api/v1/admin/model-roles/categorize': { status: 204 }
		});
		renderPage();

		const form = within(screen.getByRole('form', { name: 'Auto-categorize job' }));
		const offer = within(await form.findByRole('region', { name: 'Suggested model' }));
		expect(offer.getByText(/on Home Ollama/)).toHaveTextContent(
			'Suggested: qwen3:1.7b on Home Ollama. Run ollama pull qwen3:1.7b on that server first.'
		);
		for (const job of ['Chat job', 'Search index job']) {
			const picked = within(screen.getByRole('form', { name: job }));
			expect(picked.queryByRole('region', { name: 'Suggested model' })).toBeNull();
		}

		await fireEvent.click(offer.getByRole('button', { name: 'Use qwen3:1.7b' }));
		expect(await form.findByText('✓ Saved. Auto-categorize now uses qwen3:1.7b.')).toBeVisible();
		expect(await json(seen.find((r) => r.method === 'PUT')!)).toEqual({
			providerId: 'p1',
			model: 'qwen3:1.7b'
		});
		expect(form.queryByRole('region', { name: 'Suggested model' })).toBeNull();
	});

	it('suggests by the hardware tier and the picked provider', async () => {
		stubApi({ ...listing });
		renderPage([{ ...ollama, capabilities: { ...caps, contextTokens: 8192 } }, claude]);

		const form = within(screen.getByRole('form', { name: 'Auto-categorize job' }));
		expect(await form.findByText(/Suggested:/)).toHaveTextContent('qwen3:4b on Home Ollama');
		await fireEvent.change(form.getByLabelText('Provider'), { target: { value: 'p2' } });
		await expect
			.poll(() => form.getByRole('region', { name: 'Suggested model' }).textContent)
			.toContain('claude-haiku-5-5 on Claude');
	});

	it("sets a new Ollama provider's context window from its hardware tier", async () => {
		const seen = stubApi({
			...listing,
			'POST /api/v1/admin/model-providers': { status: 201, body: { ...ollama, id: 'p3' } }
		});
		renderPage([]);

		await fireEvent.click(screen.getByRole('button', { name: 'Add provider' }));
		const pick = dialog().getByLabelText('Provider');
		await within(pick).findByRole('option', { name: 'Ollama' });
		await fireEvent.change(pick, { target: { value: 'ollama' } });

		const hardware = dialog().getByLabelText(/Hardware/);
		expect(hardware).toHaveValue('basic');
		expect(dialog().getByLabelText(/Context window/)).toHaveValue(4096);
		expect(
			dialog().getByText(
				'Suggests qwen3:1.7b for Chat and Auto-categorize, with a 4k-token context window.'
			)
		).toBeInTheDocument();

		await fireEvent.change(hardware, { target: { value: 'standard' } });
		expect(dialog().getByLabelText(/Context window/)).toHaveValue(8192);
		expect(dialog().getByText(/Suggests qwen3:4b/)).toBeInTheDocument();
		await fireEvent.click(dialog().getByRole('button', { name: 'Save provider' }));
		await expect.poll(() => seen.some((r) => r.method === 'POST')).toBe(true);
		expect(await json(seen.find((r) => r.method === 'POST')!)).toMatchObject({
			capabilities: { contextTokens: 8192 }
		});
		// A preset without tiers asks no hardware question.
		await fireEvent.click(screen.getByRole('button', { name: 'Add provider' }));
		await fireEvent.change(dialog().getByLabelText('Provider'), { target: { value: 'anthropic' } });
		expect(dialog().queryByLabelText(/Hardware/)).toBeNull();
	});

	it('saves a role as soon as a model is picked from the list', async () => {
		const seen = stubApi({
			...listing,
			'PUT /api/v1/admin/model-roles/categorize': { status: 204 }
		});
		renderPage();

		const form = within(screen.getByRole('form', { name: 'Auto-categorize job' }));
		expect(form.queryByRole('button', { name: 'Save' })).toBeNull();
		await fireEvent.change(form.getByLabelText('Provider'), { target: { value: 'p1' } });
		expect(form.getByText('Pick a model to save.')).toBeInTheDocument();
		const model = await form.findByRole('combobox', { name: 'Model' });
		// Chat models come before embedding models for every role but Embed.
		expect(
			within(model)
				.getAllByRole('group')
				.map((g) => g.getAttribute('label'))
		).toEqual(['Chat models', 'Embedding models']);
		await fireEvent.change(model, { target: { value: 'llama3' } });

		expect(await form.findByText('✓ Saved. Auto-categorize now uses llama3.')).toBeInTheDocument();
		expect(await json(seen.find((r) => r.method === 'PUT')!)).toEqual({
			providerId: 'p1',
			model: 'llama3'
		});
		// A stored model the host no longer lists stays picked.
		const chat = within(screen.getByRole('form', { name: 'Chat job' }));
		const listed = await chat.findByRole('combobox', { name: 'Model' });
		expect(listed).toHaveValue('claude-sonnet');
		expect(
			within(listed).getByRole('option', { name: 'claude-sonnet (not listed)' })
		).toBeInTheDocument();
	});

	it('says why a provider could not list its models and takes a typed name', async () => {
		const seen = stubApi({
			...listing,
			'GET /api/v1/admin/model-providers/p2/models': {
				status: 502,
				body: { detail: "Couldn't load Claude's model list (the key was rejected)." }
			},
			'PUT /api/v1/admin/model-roles/chat': { status: 204 }
		});
		renderPage();

		const form = within(screen.getByRole('form', { name: 'Chat job' }));
		expect(
			await form.findByText(
				"Couldn't load Claude's model list (the key was rejected). Type a model name."
			)
		).toBeInTheDocument();
		const model = form.getByLabelText('Model');
		await fireEvent.input(model, { target: { value: 'claude-opus' } });
		await fireEvent.change(model);
		expect(await form.findByText('✓ Saved. Chat now uses claude-opus.')).toBeInTheDocument();
		expect(await json(seen.find((r) => r.method === 'PUT')!)).toEqual({
			providerId: 'p2',
			model: 'claude-opus'
		});
	});

	it('keeps Anthropic out of the Embed role', async () => {
		stubApi({ ...listing });
		render(ModelAdmin, {
			providers: [ollama, claude],
			roles: [...roles.slice(0, 2), { role: 'embed', providerId: 'p2', model: 'claude-opus' }]
		});

		const form = within(screen.getByRole('form', { name: 'Search index job' }));
		expect(form.getByRole('option', { name: 'Claude (no embedding models)' })).toBeDisabled();
		expect(
			form.getByText(
				'Anthropic has no embedding models. Pick Ollama or OpenAI for the search index.'
			)
		).toBeInTheDocument();
	});

	it('offers Voyage AI for Embed only and suggests its model', async () => {
		const voyage: Provider = {
			...ollama,
			id: 'p3',
			type: 'openai_compatible',
			name: 'Voyage AI',
			baseUrl: 'https://api.voyageai.com/v1',
			apiKeySet: true,
			roles: ['embed']
		};
		stubApi({
			...listing,
			'GET /api/v1/admin/model-providers/p3/models': {
				status: 200,
				body: { listable: false, models: [], suggested: 'voyage-4-lite' }
			}
		});
		render(ModelAdmin, {
			providers: [ollama, claude, voyage],
			roles: [...roles.slice(0, 2), { role: 'embed', providerId: 'p3', model: 'voyage-4-lite' }]
		});

		for (const job of ['Chat job', 'Auto-categorize job']) {
			const form = within(screen.getByRole('form', { name: job }));
			expect(form.getByRole('option', { name: 'Voyage AI (search index only)' })).toBeDisabled();
		}
		const embed = within(screen.getByRole('form', { name: 'Search index job' }));
		expect(embed.getByRole('option', { name: 'Voyage AI' })).toBeEnabled();
		expect(
			await embed.findByText(
				'This provider does not list its models. Type a model name, such as voyage-4-lite.'
			)
		).toBeInTheDocument();
		expect(embed.getByLabelText('Model')).toHaveAttribute('placeholder', 'voyage-4-lite');
	});

	it('suggests the default embedding model for Embed', async () => {
		stubApi({
			...listing,
			'GET /api/v1/admin/model-providers/p1/models': {
				status: 200,
				body: { listable: true, models: ['llama3', 'embeddinggemma', 'nomic-embed-text'] }
			}
		});
		renderPage();

		const form = within(screen.getByRole('form', { name: 'Search index job' }));
		const model = await form.findByRole('combobox', { name: 'Model' });
		expect(
			within(model).getByRole('option', { name: 'embeddinggemma (suggested)' })
		).toBeInTheDocument();
		expect(
			form.getByText('Suggested: embeddinggemma (ollama pull embeddinggemma).')
		).toBeInTheDocument();
	});

	it('marks the built-in embedder as the default for Embed', async () => {
		const builtin: Provider = {
			...ollama,
			id: 'p4',
			type: 'builtin',
			name: 'Built-in (Granite small r2)',
			baseUrl: '',
			roles: ['embed']
		};
		stubApi({
			...listing,
			'GET /api/v1/admin/model-providers/p4/models': {
				status: 200,
				body: { listable: true, models: ['granite-embedding-small-english-r2'] }
			}
		});
		render(ModelAdmin, {
			providers: [ollama, claude, builtin],
			roles: [
				...roles.slice(0, 2),
				{ role: 'embed', providerId: 'p4', model: 'granite-embedding-small-english-r2' }
			]
		});

		const chat = within(screen.getByRole('form', { name: 'Chat job' }));
		expect(
			chat.getByRole('option', { name: 'Built-in (Granite small r2) (search index only)' })
		).toBeDisabled();
		const embed = within(screen.getByRole('form', { name: 'Search index job' }));
		expect(
			embed.getByRole('option', { name: 'Built-in (Granite small r2), the default' })
		).toBeEnabled();
		expect(embed.getByRole('option', { name: 'Home Ollama' })).toBeEnabled();
		expect(
			await embed.findByText(
				'The default. It runs inside Mithrandir, so nothing leaves your server.'
			)
		).toBeInTheDocument();

		// It runs in-process: nothing to test, edit or delete.
		const item = row('Built-in (Granite small r2)');
		expect(item.getByText('Built-in')).toBeInTheDocument();
		expect(item.queryByRole('button')).toBeNull();
	});

	it('points a huge library at a faster embedding model than the built-in one', async () => {
		const builtin: Provider = {
			...ollama,
			id: 'p4',
			type: 'builtin',
			name: 'Built-in (Granite small r2)',
			baseUrl: '',
			roles: ['embed']
		};
		stubApi({
			...listing,
			'GET /api/v1/admin/model-providers/p4/models': {
				status: 200,
				body: { listable: true, models: ['granite-embedding-small-english-r2'] }
			}
		});
		render(ModelAdmin, {
			providers: [ollama, claude, builtin],
			roles: [
				...roles.slice(0, 2),
				{ role: 'embed', providerId: 'p4', model: 'granite-embedding-small-english-r2' }
			],
			films: 200_000
		});

		const embed = within(screen.getByRole('form', { name: 'Search index job' }));
		expect(
			await embed.findByText(
				/Your 200,000 films take it about 2 hours to index on a 4-core server; an embedding model on Ollama or a cloud provider is much faster\./
			)
		).toBeInTheDocument();
	});
});

describe('cloud embedding suggestion', () => {
	const builtin: Provider = {
		...ollama,
		id: 'p4',
		type: 'builtin',
		name: 'Built-in',
		baseUrl: '',
		roles: ['embed']
	};
	const openrouter: Provider = {
		...ollama,
		id: 'p5',
		type: 'openai_compatible',
		name: 'OpenRouter',
		baseUrl: 'https://openrouter.ai/api/v1',
		apiKeySet: true
	};
	const routerPreset = { ...presets[0], id: 'openrouter', name: 'OpenRouter' };

	it('costs a cent or so per 10,000 films', () => {
		expect(cloudEmbedCost(21)).toBe('under $0.01');
		expect(cloudEmbedCost(10_000)).toBe('about $0.03');
		expect(cloudEmbedCost(100_000)).toBe('about $0.26');
	});

	it('offers OpenRouter’s text-embedding-3-small next to the built-in default and saves it', async () => {
		const seen = stubApi({
			'GET /api/v1/admin/model-provider-presets': {
				status: 200,
				body: { presets: [{ ...routerPreset, baseUrl: 'https://openrouter.ai/api/v1' }] }
			},
			'GET /api/v1/admin/model-providers/p4/models': {
				status: 200,
				body: { listable: true, models: ['granite'] }
			},
			'GET /api/v1/admin/model-providers/p5/models': {
				status: 200,
				body: { listable: true, models: ['openai/gpt-5'] }
			},
			'PUT /api/v1/admin/model-roles/embed': { status: 204 }
		});
		render(ModelAdmin, {
			providers: [openrouter, builtin],
			roles: [
				{ role: 'chat', providerId: null, model: null },
				{ role: 'categorize', providerId: null, model: null },
				{ role: 'embed', providerId: 'p4', model: 'granite' }
			],
			films: 4200
		});

		const embed = within(screen.getByRole('form', { name: 'Search index job' }));
		const options = embed.getAllByRole('option').map((o) => o.textContent?.trim());
		expect(options.slice(1, 3)).toEqual(['Built-in, the default', 'OpenRouter']);
		const offer = within(await embed.findByRole('region', { name: 'Suggested cloud model' }));
		expect(offer.getByText(/openai\/text-embedding-3-small on OpenRouter/)).toBeInTheDocument();
		expect(
			offer.getByText(/Embedding your 4,200 films costs about \$0\.01, once\./)
		).toBeInTheDocument();
		expect(
			offer.getByText(/titles, cast and summaries are sent to OpenRouter/)
		).toBeInTheDocument();

		await fireEvent.click(offer.getByRole('button', { name: 'Use openai/text-embedding-3-small' }));
		expect(
			await embed.findByText('✓ Saved. Search index now uses openai/text-embedding-3-small.')
		).toBeInTheDocument();
		const put = seen.find((r) => r.method === 'PUT')!;
		expect(await json(put)).toEqual({ providerId: 'p5', model: 'openai/text-embedding-3-small' });
		expect(embed.queryByRole('region', { name: 'Suggested cloud model' })).toBeNull();
	});

	it('offers nothing without a provider that has the model', async () => {
		stubApi(listing);
		renderPage();
		const embed = within(screen.getByRole('form', { name: 'Search index job' }));
		await embed.findByRole('combobox', { name: 'Model' });
		expect(embed.queryByRole('region', { name: 'Suggested cloud model' })).toBeNull();
	});
});
