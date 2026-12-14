import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it } from 'vitest';
import { setSession } from '#lib/session.svelte.ts';
import { dropdownOptions, pickOption } from '#lib/testing/dropdown.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import ModelAdmin from './ModelAdmin.svelte';
import {
	ModelSettings,
	type ChatModel,
	type Provider,
	type ProviderBody,
	type Role
} from './settings.svelte';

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
const claude: Provider = { ...ollama, id: 'p2', type: 'anthropic', name: 'Claude', baseUrl: '' };
const builtin: Provider = {
	...ollama,
	id: 'p3',
	type: 'builtin',
	name: 'Built-in',
	roles: ['embed']
};
const roles: Role[] = [
	{ role: 'chat', providerId: 'p2', model: 'claude-sonnet' },
	{ role: 'categorize', providerId: null, model: null },
	{ role: 'embed', providerId: 'p1', model: 'nomic-embed-text' }
];
const model = (m: Partial<ChatModel>): ChatModel => ({
	id: '1',
	providerId: 'p2',
	model: 'claude-sonnet',
	name: 'Claude Sonnet',
	note: '',
	default: false,
	local: false,
	createdAt: '2026-12-14T10:00:00Z',
	updatedAt: '2026-12-14T10:00:00Z',
	...m
});
const sonnet = model({ note: 'Sharpest picks', default: true });
const qwen = model({ id: '2', providerId: 'p1', model: 'qwen3:8b', name: 'Qwen3 8B', local: true });
const listing = {
	'GET /api/v1/admin/model-providers/p1/models': {
		status: 200,
		body: { listable: true, models: ['qwen3:8b', 'gemma4:12b', 'nomic-embed-text'] }
	},
	'GET /api/v1/admin/model-provider-presets': { status: 200, body: { presets: [] } }
};
const works = (m: string) => ({
	status: 200,
	body: { model: m, tools: { ok: true }, structuredOutput: { ok: true } }
});
const fails = (m: string, error: string) => ({
	status: 200,
	body: {
		model: m,
		tools: { ok: false, kind: 'unsupported', error },
		structuredOutput: { ok: true }
	}
});
const json = async (r: Request) => JSON.parse(await r.text());

beforeEach(() =>
	setSession({ id: 'u1', username: 'mike', displayName: 'Mike', role: 'admin' }, 'tok')
);

const renderPage = (chatModels = [sonnet, qwen], fixed = false) =>
	render(ModelAdmin, { providers: [ollama, claude, builtin], roles, chatModels, fixed });
const job = () => within(screen.getByRole('region', { name: 'Chat job' }));
const row = (name: string) => within(job().getByRole('listitem', { name }));
const health = (name: string) => screen.getByRole('status', { name: `${name} health` });

describe('Chat models in Settings', () => {
	it('lists the offered models with the default, where each runs and what people see', () => {
		stubApi({ ...listing });
		renderPage();
		const items = job().getAllByRole('listitem');
		expect(items.map((li) => li.getAttribute('aria-label'))).toEqual(['Claude Sonnet', 'Qwen3 8B']);
		expect(items[0]).toHaveTextContent('Claude Sonnet Default Cloud');
		expect(items[0]).toHaveTextContent('“Sharpest picks” · claude-sonnet on Claude');
		expect(items[1]).toHaveTextContent('Qwen3 8B Local');
		expect(items[1]).toHaveTextContent('qwen3:8b on Home Ollama');
		expect(row('Claude Sonnet').queryByRole('button', { name: 'Make default' })).toBeNull();
		expect(row('Qwen3 8B').getByRole('button', { name: 'Make default' })).toBeVisible();
		expect(health('Chat')).toHaveTextContent('Not checked yet');
		// The other jobs keep their single pick.
		expect(screen.getByRole('form', { name: 'Auto-categorize job' })).toBeVisible();
		expect(screen.queryByRole('form', { name: 'Chat job' })).toBeNull();
	});

	it('checks every model when asked and says how many work', async () => {
		const seen = stubApi({
			...listing,
			'POST /api/v1/admin/model-providers/p2/test': works('claude-sonnet'),
			'POST /api/v1/admin/model-providers/p1/test': fails('qwen3:8b', 'no tool call')
		});
		renderPage();
		expect(seen).toHaveLength(0);
		await fireEvent.click(job().getByRole('button', { name: 'Check all' }));
		await expect.poll(() => health('Chat').textContent).toContain('1 of 2 working');
		expect(health('Claude Sonnet')).toHaveTextContent('Working');
		expect(health('Qwen3 8B')).toHaveTextContent('Not working');
		expect(row('Qwen3 8B').getByText('no tool call')).toBeVisible();
	});

	it('makes another model the default', async () => {
		const seen = stubApi({
			...listing,
			'PUT /api/v1/admin/chat-models/2/default': { status: 204 }
		});
		renderPage();
		await fireEvent.click(row('Qwen3 8B').getByRole('button', { name: 'Make default' }));
		await expect.poll(() => row('Qwen3 8B').queryByText('Default')).not.toBeNull();
		expect(row('Claude Sonnet').queryByText('Default')).toBeNull();
		expect(row('Claude Sonnet').getByRole('button', { name: 'Make default' })).toBeVisible();
		expect(seen.filter((r) => r.method !== 'GET').map((r) => new URL(r.url).pathname)).toEqual([
			'/api/v1/admin/chat-models/2/default'
		]);
	});

	it('renames a model, changes its note and removes one that is not the default', async () => {
		const seen = stubApi({
			...listing,
			'PUT /api/v1/admin/chat-models/2': {
				status: 200,
				body: { ...qwen, name: 'Quick Qwen', note: 'Fast answers' }
			},
			'DELETE /api/v1/admin/chat-models/2': { status: 204 }
		});
		renderPage();
		await fireEvent.click(row('Qwen3 8B').getByRole('button', { name: 'Edit' }));
		const form = within(screen.getByRole('form', { name: 'Edit Qwen3 8B' }));
		await fireEvent.input(form.getByLabelText('Name people see'), {
			target: { value: ' Quick Qwen ' }
		});
		await fireEvent.input(form.getByLabelText('Note people see'), {
			target: { value: 'Fast answers' }
		});
		await fireEvent.click(form.getByRole('button', { name: 'Save' }));
		await expect.poll(() => job().queryByRole('listitem', { name: 'Quick Qwen' })).not.toBeNull();
		expect(await json(seen.find((r) => r.method === 'PUT')!)).toEqual({
			name: 'Quick Qwen',
			note: 'Fast answers'
		});
		expect(job().getByRole('listitem', { name: 'Quick Qwen' })).toHaveTextContent('“Fast answers”');

		// The default has no Remove.
		await fireEvent.click(row('Claude Sonnet').getByRole('button', { name: 'Edit' }));
		const def = within(screen.getByRole('form', { name: 'Edit Claude Sonnet' }));
		expect(def.queryByRole('button', { name: 'Remove' })).toBeNull();
		await fireEvent.click(def.getByRole('button', { name: 'Cancel' }));

		// Remove asks once, naming the model and what stays.
		await fireEvent.click(row('Quick Qwen').getByRole('button', { name: 'Edit' }));
		const quick = within(screen.getByRole('form', { name: 'Edit Quick Qwen' }));
		await fireEvent.click(quick.getByRole('button', { name: 'Remove' }));
		const ask = await screen.findByRole('dialog', { name: 'Remove Quick Qwen from chat?' });
		expect(ask).toHaveTextContent('anyone who did goes back to Claude Sonnet');
		expect(seen.some((r) => r.method === 'DELETE')).toBe(false);
		await fireEvent.click(within(ask).getByRole('button', { name: 'Cancel' }));
		expect(job().getByRole('listitem', { name: 'Quick Qwen' })).toBeInTheDocument();
		await fireEvent.click(quick.getByRole('button', { name: 'Remove' }));
		await fireEvent.click(
			within(await screen.findByRole('dialog', { name: 'Remove Quick Qwen from chat?' })).getByRole(
				'button',
				{ name: 'Remove' }
			)
		);
		await expect.poll(() => job().queryByRole('listitem', { name: 'Quick Qwen' })).toBeNull();
		expect(seen.at(-1)?.method).toBe('DELETE');
	});

	it('adds a model once it can call tools, named after the model unless renamed', async () => {
		const added = model({
			id: '3',
			providerId: 'p1',
			model: 'gemma4:12b',
			name: 'Gemma 4',
			note: 'Good with older films',
			local: true
		});
		const seen = stubApi({
			...listing,
			'POST /api/v1/admin/model-providers/p1/test': [
				fails('gemma4:12b', 'no tool call'),
				works('gemma4:12b')
			],
			'POST /api/v1/admin/chat-models': { status: 201, body: added }
		});
		renderPage();
		await fireEvent.click(job().getByRole('button', { name: 'Add a model' }));
		const form = within(screen.getByRole('form', { name: 'Add a chat model' }));
		// Only providers with chat models are offered.
		expect(await dropdownOptions(form.getByRole('combobox', { name: 'Provider' }))).toEqual([
			'Home Ollama',
			'Claude'
		]);
		await pickOption(form.getByRole('combobox', { name: 'Provider' }), 'Home Ollama');
		await expect.poll(() => form.queryByRole('combobox', { name: 'Model' })).not.toBeNull();
		await pickOption(form.getByRole('combobox', { name: 'Model' }), 'gemma4:12b');
		expect(form.getByLabelText('Name people see')).toHaveValue('gemma4:12b');
		await fireEvent.input(form.getByLabelText('Name people see'), { target: { value: 'Gemma 4' } });
		await fireEvent.input(form.getByLabelText('Note people see'), {
			target: { value: 'Good with older films' }
		});

		// A model that cannot call tools is not added, and says why.
		await fireEvent.click(form.getByRole('button', { name: 'Add and check' }));
		await expect
			.poll(() => form.queryByRole('alert')?.textContent)
			.toBe("gemma4:12b cannot use chat's tools: no tool call");
		expect(seen.filter((r) => r.url.endsWith('/chat-models'))).toHaveLength(0);

		await fireEvent.click(form.getByRole('button', { name: 'Add and check' }));
		await expect.poll(() => job().queryByRole('listitem', { name: 'Gemma 4' })).not.toBeNull();
		expect(await json(seen.find((r) => r.url.endsWith('/chat-models'))!)).toEqual({
			providerId: 'p1',
			model: 'gemma4:12b',
			name: 'Gemma 4',
			note: 'Good with older films'
		});
		expect(health('Gemma 4')).toHaveTextContent('Working');
		expect(screen.queryByRole('form', { name: 'Add a chat model' })).toBeNull();
	});

	it('makes the first model offered the default', async () => {
		const added = model({
			id: '3',
			providerId: 'p1',
			model: 'qwen3:8b',
			name: 'qwen3:8b',
			local: true
		});
		const seen = stubApi({
			...listing,
			'POST /api/v1/admin/model-providers/p1/test': works('qwen3:8b'),
			'POST /api/v1/admin/chat-models': { status: 201, body: added },
			'PUT /api/v1/admin/chat-models/3/default': { status: 204 }
		});
		renderPage([]);
		expect(health('Chat')).toHaveTextContent('No model offered');
		await fireEvent.click(job().getByRole('button', { name: 'Add a model' }));
		const form = within(screen.getByRole('form', { name: 'Add a chat model' }));
		await pickOption(form.getByRole('combobox', { name: 'Provider' }), 'Home Ollama');
		await expect.poll(() => form.queryByRole('combobox', { name: 'Model' })).not.toBeNull();
		await pickOption(form.getByRole('combobox', { name: 'Model' }), 'qwen3:8b');
		await fireEvent.click(form.getByRole('button', { name: 'Add and check' }));
		await expect.poll(() => row('qwen3:8b').queryByText('Default')).not.toBeNull();
		expect(seen.at(-1)?.url).toContain('/chat-models/3/default');
	});

	it('shows a demo its models read-only', () => {
		stubApi({ ...listing });
		renderPage([sonnet, qwen], true);
		expect(job().queryByRole('button', { name: 'Add a model' })).toBeNull();
		expect(job().queryByRole('button', { name: 'Edit' })).toBeNull();
		expect(job().queryByRole('button', { name: 'Make default' })).toBeNull();
		expect(job().getByRole('button', { name: 'Check all' })).toBeVisible();
	});

	it('reloads where each model runs after its provider moves', async () => {
		stubApi({
			'PUT /api/v1/admin/model-providers/p1': {
				status: 200,
				body: { ...ollama, baseUrl: 'https://ollama.example.com' }
			},
			'GET /api/v1/admin/chat-models': {
				status: 200,
				body: { models: [{ ...qwen, local: false }, sonnet] }
			}
		});
		const settings = new ModelSettings([ollama, claude], roles, false, [sonnet, qwen]);
		const body = { name: ollama.name, baseUrl: 'https://ollama.example.com' } as ProviderBody;
		expect(await settings.save(body, 'p1')).toBe('');
		expect(settings.chatModels?.map((m) => [m.name, m.local])).toEqual([
			['Claude Sonnet', false],
			['Qwen3 8B', false]
		]);
	});
});
