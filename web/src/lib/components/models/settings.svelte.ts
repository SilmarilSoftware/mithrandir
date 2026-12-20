import { api, problemDetail } from '#lib/api/client.ts';
import type { components } from '#lib/api/schema.js';
import { roughDuration } from '#lib/time.ts';

export type Provider = components['schemas']['ModelProvider'];
export type ProviderBody = components['schemas']['ModelProviderBody'];
export type ProviderType = Provider['type'];
export type Role = components['schemas']['ModelRole'];
export type TestResult = components['schemas']['TestModelProviderOutputBody'];
// The host's models; error says why they could not be listed.
export type ModelList = components['schemas']['ProviderModelsOutputBody'] & { error?: string };
export type Preset = components['schemas']['ModelProviderPreset'];
export type Capabilities = Provider['capabilities'];
export type Tier = components['schemas']['HardwareTier'];
export type ChatModel = components['schemas']['ChatModel'];

export const providerTypes: { value: ProviderType; label: string; needsUrl: boolean }[] = [
	{ value: 'ollama', label: 'Ollama', needsUrl: true },
	{ value: 'openai_compatible', label: 'OpenAI-compatible', needsUrl: true },
	{ value: 'anthropic', label: 'Anthropic', needsUrl: false },
	{ value: 'google', label: 'Google', needsUrl: false },
	{ value: 'builtin', label: 'Built-in', needsUrl: false }
];

export type IndexSummary = components['schemas']['HomeIndex'];

// Each role as the job it does, in the words the settings page uses.
export const jobs: Record<Role['role'], { label: string; what: string }> = {
	chat: { label: 'Chat', what: 'Talks with you and drafts collections.' },
	categorize: {
		label: 'Auto-categorize',
		what: 'Judges groups in bulk. Needs a 4k-token context window; 6k to 8k judges better.'
	},
	embed: {
		label: 'Search index',
		what: 'Describes each movie and show so chat can find it by what it is about.'
	}
};

// Whether a job's model works, as a dot and a line of text.
export type Health = { tone: 'good' | 'bad' | 'quiet'; text: string };

// The search index's health over every library: how many films are indexed,
// or that indexing failed or is running.
export function indexHealth(indexes: IndexSummary[]): Health {
	const embedded = indexes.reduce((n, i) => n + i.itemsEmbedded, 0);
	const total = indexes.reduce((n, i) => n + i.itemsTotal, 0);
	if (indexes.some((i) => i.state === 'failed'))
		return { tone: 'bad', text: 'Indexing failed. Open the library to see why.' };
	if (indexes.some((i) => i.state === 'building'))
		return { tone: 'quiet', text: `Indexing: ${embedded} of ${total} titles` };
	if (total === 0) return { tone: 'quiet', text: 'Nothing indexed yet' };
	return {
		tone: embedded === total ? 'good' : 'quiet',
		text: `${embedded} of ${total} titles indexed`
	};
}

// The jobs a provider test checks: Chat needs tool calls, Auto-categorize
// needs structured output. The search index shows how much is indexed instead.
export type CheckedRole = 'chat' | 'categorize';
export const checkedRoles: CheckedRole[] = ['chat', 'categorize'];

// The last check of a job's model: whether it works and, if not, the
// server's one-line reason and its kind (auth, unreachable, model, …).
export type Check = {
	ok: boolean;
	reason: string;
	kind?: string;
	providerId: string;
	model: string;
};

// What a provider test says about one job's model.
export function checkOf(
	role: CheckedRole,
	r: TestResult | string
): Pick<Check, 'ok' | 'reason' | 'kind'> {
	if (typeof r === 'string') return { ok: false, reason: r };
	const check = role === 'chat' ? r.tools : r.structuredOutput;
	return check.ok
		? { ok: true, reason: '' }
		: { ok: false, reason: check.error || 'The check failed.', kind: check.kind };
}

// A failure the admin fixes in the provider: a rejected key or a spent cap.
export const fixInProvider = (c: Check | 'checking' | undefined) =>
	typeof c === 'object' && !c.ok && (c.kind === 'auth' || c.kind === 'cap');

// The failure to say once for its provider instead of once per job: when
// Chat and Auto-categorize use the same provider and both failed for the same
// reason. A pick clears its job's check, so a check always matches its pick.
export function sharedFailures(
	checks: ModelSettings['checks']
): { providerId: string; check: Check }[] {
	const [a, b] = checkedRoles.map((r) => checks[r]);
	if (typeof a !== 'object' || typeof b !== 'object' || a.ok || b.ok) return [];
	return a.providerId === b.providerId && a.reason === b.reason
		? [{ providerId: a.providerId, check: a }]
		: [];
}

export const typeLabel = (t: ProviderType) => providerTypes.find((p) => p.value === t)?.label ?? t;

// Any other server that speaks the OpenAI API, after the shipped presets.
export const customPreset: Preset = {
	id: 'custom',
	name: 'Other OpenAI-compatible server',
	type: 'openai_compatible',
	baseUrl: '',
	authHeader: 'Authorization: Bearer',
	modelList: 'openai',
	keyRequired: false,
	supported: true,
	capabilities: { tools: true, jsonSchema: false, streaming: false, contextTokens: 0 },
	suggested: {},
	note: 'LM Studio, vLLM, llama.cpp, LiteLLM or any server that speaks the OpenAI API.'
};

// The presets in the order the Provider list shows them: by name, ignoring
// case, with the custom catch-all last. A new preset lands in place by itself.
export function sortPresets(presets: Preset[]): Preset[] {
	const last = (p: Preset) => (p.id === customPreset.id ? 1 : 0);
	return presets.toSorted(
		(a, b) => last(a) - last(b) || a.name.localeCompare(b.name, 'en', { sensitivity: 'base' })
	);
}

// The preset a stored provider was most likely made from: the one with its
// type and base URL, else the only preset of its type, else the custom one.
export function presetFor(p: Pick<Provider, 'type' | 'baseUrl'>, presets: Preset[]): Preset {
	const trim = (u: string) => u.replace(/\/+$/, '');
	const sameType = presets.filter((x) => x.type === p.type);
	return (
		sameType.find((x) => trim(x.baseUrl) === trim(p.baseUrl)) ??
		(sameType.length === 1 && p.type !== 'openai_compatible' ? sameType[0] : customPreset)
	);
}

// The hardware tier a local host is on: the largest whose context window
// fits the provider's, else the smallest.
export const tierFor = (tiers: Tier[], contextTokens: number): Tier | undefined =>
	tiers.findLast((t) => contextTokens >= t.contextTokens) ?? tiers[0];

// The model the server suggests for a job on a provider, from the preset it
// was made from and, on a local host, its tier (internal/ai/defaults.go).
// '' when there is none.
export function suggestionFor(p: Provider, role: Role['role'], presets: Preset[]): string {
	const preset = presetFor(p, presets);
	const tier = tierFor(preset.tiers ?? [], p.capabilities.contextTokens);
	return tier?.suggested[role] || preset.suggested[role] || '';
}

// Whether two base URLs name the same scheme, host and port. The server keeps a
// stored key only while they do; a key only ever goes to the host it was entered for.
export function sameHost(a: string, b: string): boolean {
	const origin = (u: string) => URL.parse(u)?.origin ?? u;
	return origin(a) === origin(b);
}

// Whether a model name looks like an embedding model (nomic-embed-text,
// text-embedding-3-small, all-minilm, bge-m3). Only used to sort the list.
export const isEmbedding = (model: string) => /embed|minilm|(^|[/:-])bge|(^|[/-])e5-/i.test(model);

// The embedding model to suggest for Embed, picked with the eval set.
export const suggestedEmbedModel = 'embeddinggemma';

// OpenAI's small embedding model, suggested for Embed on a provider that has
// it (issue #223): on the OpenAI and OpenRouter presets by name, and on any
// other OpenAI-compatible host that lists it. It costs $0.02 per million
// tokens on both.
export const cloudEmbedModels: Record<string, string> = {
	openai: 'text-embedding-3-small',
	openrouter: 'openai/text-embedding-3-small'
};
const cloudEmbedDollarsPerMillion = 0.02;
// Tokens in one film's document: its title, cast and summary (index.Document).
const tokensPerFilm = 130;

// The builtin model embeds about this many films a second on a 4-core
// server (docs/testing.md, "Load test"); a library this big takes it long enough that
// the Embed card points at a faster model.
const builtinFilmsPerSecond = 30;
export const builtinSlowFilms = 50_000;

// About how long the builtin model takes to index films on a 4-core server.
export function builtinIndexTime(films: number): string {
	return roughDuration(films / builtinFilmsPerSecond);
}

// The one-time cost of embedding films with the cloud model, such as
// "under $0.01" or "about $0.26".
export function cloudEmbedCost(films: number): string {
	const dollars = (films * tokensPerFilm * cloudEmbedDollarsPerMillion) / 1e6;
	return dollars < 0.01 ? 'under $0.01' : `about $${dollars.toFixed(2)}`;
}

// The builtin provider runs the default embedding model inside Mithrandir.
// Startup picks it for Embed, and it has nothing to test or edit.
export const isBuiltin = (p: Pick<Provider, 'type'> | undefined) => p?.type === 'builtin';

// Whether a provider type can serve the Embed role. Anthropic has no
// embedding models (the server refuses the pick too).
export const canEmbed = (t: ProviderType) => t !== 'anthropic';

// Whether a provider can be picked for a role. The server lists the roles it
// serves (the built-in provider serves only Embed) and refuses any other pick.
export const servesRole = (p: Provider, role: Role['role']) =>
	(role !== 'embed' || canEmbed(p.type)) && (!p.roles || p.roles.includes(role));

// "200k" for a context window; '' when unknown.
export const contextLabel = (tokens: number) =>
	tokens <= 0 ? '' : tokens >= 1000 ? `${Math.round(tokens / 1000)}k` : `${tokens}`;

// A readable list of what a model supports, such as "tool calling, 200k context".
export function capabilitySummary(c: Capabilities): string {
	const parts = [
		c.tools && 'tool calling',
		c.jsonSchema && 'JSON schema output',
		c.streaming && 'streaming',
		c.contextTokens > 0 && `${contextLabel(c.contextTokens)} context`
	].filter(Boolean);
	return parts.length ? parts.join(', ') : 'nothing reported';
}

// Chat models in the order the server lists them: by name, ignoring case.
const byName = (a: ChatModel, b: ChatModel) =>
	a.name.localeCompare(b.name, 'en', { sensitivity: 'base' }) || Number(a.id) - Number(b.id);

// Result of an action: the error message to show, or '' on success.
type Outcome = Promise<string>;

// The admin's providers and role assignments, shared by the settings page's
// components. Each action calls the API and updates the local copy on success.
export class ModelSettings {
	providers = $state<Provider[]>([]);
	roles = $state<Role[]>([]);
	// The last check of Chat's and Auto-categorize's models, while their pick stands.
	checks = $state<Partial<Record<CheckedRole, Check | 'checking'>>>({});
	// The chat models people can pick, on the Settings page; undefined in
	// setup, which picks one chat model like the other jobs.
	chatModels = $state<ChatModel[] | undefined>();
	// The last check of each offered chat model, by its ID.
	chatChecks = $state<Record<string, Check | 'checking'>>({});
	// A demo instance's settings are fixed: the page shows them read-only.
	readonly fixed: boolean;
	// A plain cache, not state: nothing renders from it directly.
	private modelLists: Record<string, Promise<ModelList>> = {};
	private presetList?: Promise<Preset[]>;

	constructor(providers: Provider[], roles: Role[], fixed = false, chatModels?: ChatModel[]) {
		this.providers = providers;
		this.roles = roles;
		this.fixed = fixed;
		this.chatModels = chatModels;
	}

	provider(id: string | null): Provider | undefined {
		return this.providers.find((p) => p.id === id);
	}

	async save(body: ProviderBody, id?: string): Outcome {
		const { data, error } = id
			? await api.PUT('/api/v1/admin/model-providers/{id}', { params: { path: { id } }, body })
			: await api.POST('/api/v1/admin/model-providers', { body });
		if (!data) return problemDetail(error, 'Could not save the provider.');
		const i = this.providers.findIndex((p) => p.id === data.id);
		if (i >= 0) this.providers[i] = data;
		else this.providers.push(data);
		delete this.modelLists[data.id];
		// A changed key or host may fix, or break, its jobs: check them again.
		for (const r of this.roles)
			if (r.providerId === data.id) delete this.checks[r.role as CheckedRole];
		for (const m of this.chatModels ?? [])
			if (m.providerId === data.id) delete this.chatChecks[m.id];
		// A changed address can move its models between Local and Cloud.
		if (this.chatModels?.some((m) => m.providerId === data.id)) await this.reloadChatModels();
		return '';
	}

	// Reloads the offered chat models; a failed load keeps the ones shown.
	private async reloadChatModels() {
		const { data } = await api.GET('/api/v1/admin/chat-models');
		if (data) this.chatModels = (data.models ?? []).toSorted(byName);
	}

	async remove(id: string): Outcome {
		const { error } = await api.DELETE('/api/v1/admin/model-providers/{id}', {
			params: { path: { id } }
		});
		if (error) return problemDetail(error, 'Could not delete the provider.');
		this.providers = this.providers.filter((p) => p.id !== id);
		// The chat models it offered went with it.
		this.chatModels = this.chatModels?.filter((m) => m.providerId !== id);
		return '';
	}

	async test(id: string, model: string): Promise<TestResult | string> {
		const { data, error } = await api.POST('/api/v1/admin/model-providers/{id}/test', {
			params: { path: { id } },
			body: { model }
		});
		return data ?? problemDetail(error, 'Could not run the test.');
	}

	// The shipped presets plus the custom one, fetched once. If they cannot be
	// loaded the form still offers every provider type through the custom one.
	presets(): Promise<Preset[]> {
		this.presetList ??= api
			.GET('/api/v1/admin/model-provider-presets')
			.then(({ data }) => sortPresets([...(data?.presets ?? []), customPreset]));
		return this.presetList;
	}

	// The host's models, fetched once per provider. A failure reads as "not
	// listable" with the reason, so the admin can still type a model name.
	models(id: string): Promise<ModelList> {
		this.modelLists[id] ??= api
			.GET('/api/v1/admin/model-providers/{id}/models', { params: { path: { id } } })
			.then(({ data, error }) => {
				if (data) return data;
				delete this.modelLists[id];
				return {
					listable: false,
					models: [],
					error: problemDetail(error, 'The provider did not answer.')
				};
			});
		return this.modelLists[id];
	}

	// The cloud embedding model each provider offers, by provider ID, for the
	// providers that offer one. An OpenAI-compatible host made from neither
	// the OpenAI nor the OpenRouter preset offers it when it lists it.
	async cloudEmbeds(): Promise<Record<string, string>> {
		const hosts = this.providers.filter(
			(p) => p.type === 'openai_compatible' && servesRole(p, 'embed')
		);
		if (hosts.length === 0) return {};
		const presets = await this.presets();
		const found = await Promise.all(
			hosts.map(async (p): Promise<[string, string] | null> => {
				const named = cloudEmbedModels[presetFor(p, presets).id];
				if (named) return [p.id, named];
				const { models } = await this.models(p.id);
				const listed = Object.values(cloudEmbedModels).find((m) => models?.includes(m));
				return listed ? [p.id, listed] : null;
			})
		);
		return Object.fromEntries(found.filter((f) => f !== null));
	}

	// A model to suggest for a job with none picked: on the picked provider,
	// else on the first provider that has one.
	async suggestion(
		role: Role['role'],
		providerId: string
	): Promise<{ provider: Provider; model: string } | undefined> {
		const presets = await this.presets();
		const candidates = providerId
			? this.providers.filter((p) => p.id === providerId)
			: this.providers.filter((p) => servesRole(p, role));
		for (const provider of candidates) {
			const model = suggestionFor(provider, role, presets);
			if (model) return { provider, model };
		}
		return undefined;
	}

	async assign(role: Role['role'], providerId: string, model: string): Outcome {
		const { error } = await api.PUT('/api/v1/admin/model-roles/{role}', {
			params: { path: { role } },
			body: { providerId, model }
		});
		if (error) return problemDetail(error, 'Could not assign the model.');
		const i = this.roles.findIndex((r) => r.role === role);
		if (i >= 0) this.roles[i] = { role, providerId, model };
		delete this.checks[role as CheckedRole];
		return '';
	}

	// Runs a provider test on the job's model and keeps what it says, unless
	// the job's pick changed meanwhile.
	async check(role: CheckedRole): Promise<void> {
		const picked = () => this.roles.find((r) => r.role === role);
		const { providerId, model } = picked() ?? {};
		if (!providerId || !model) return;
		this.checks[role] = 'checking';
		const result = checkOf(role, await this.test(providerId, model));
		const now = picked();
		if (now?.providerId === providerId && now.model === model)
			this.checks[role] = { ...result, providerId, model };
	}
	// Offers a provider's model for chat once a provider test shows it can
	// call chat's tools. The first model offered becomes the default.
	async addChatModel(body: {
		providerId: string;
		model: string;
		name: string;
		note: string;
	}): Outcome {
		const check = checkOf('chat', await this.test(body.providerId, body.model));
		if (!check.ok) return `${body.model} cannot use chat's tools: ${check.reason}`;
		const { data, error } = await api.POST('/api/v1/admin/chat-models', { body });
		if (!data) return problemDetail(error, 'Could not add the model.');
		this.chatModels = [...(this.chatModels ?? []), data].toSorted(byName);
		this.chatChecks[data.id] = { ...check, providerId: data.providerId, model: data.model };
		if (!this.chatModels.some((m) => m.default)) return this.makeChatModelDefault(data.id);
		return '';
	}

	async updateChatModel(id: string, name: string, note: string): Outcome {
		const { data, error } = await api.PUT('/api/v1/admin/chat-models/{id}', {
			params: { path: { id } },
			body: { name, note }
		});
		if (!data) return problemDetail(error, 'Could not save the model.');
		this.chatModels = this.chatModels?.map((m) => (m.id === id ? data : m)).toSorted(byName);
		return '';
	}

	async removeChatModel(id: string): Outcome {
		const { error } = await api.DELETE('/api/v1/admin/chat-models/{id}', {
			params: { path: { id } }
		});
		if (error) return problemDetail(error, 'Could not remove the model.');
		this.chatModels = this.chatModels?.filter((m) => m.id !== id);
		delete this.chatChecks[id];
		return '';
	}

	// Makes an offered model the one new chats start on, which is the chat
	// job's model.
	async makeChatModelDefault(id: string): Outcome {
		const { error } = await api.PUT('/api/v1/admin/chat-models/{id}/default', {
			params: { path: { id } }
		});
		if (error) return problemDetail(error, 'Could not make it the default.');
		this.chatModels = this.chatModels?.map((m) => ({ ...m, default: m.id === id }));
		const picked = this.chatModels?.find((m) => m.id === id);
		const i = this.roles.findIndex((r) => r.role === 'chat');
		if (picked && i >= 0)
			this.roles[i] = { role: 'chat', providerId: picked.providerId, model: picked.model };
		return '';
	}

	// Runs a provider test on offered chat models, all of them by default, and
	// keeps what each says.
	async checkChatModels(ids = (this.chatModels ?? []).map((m) => m.id)): Promise<void> {
		await Promise.all(
			ids.map(async (id) => {
				const m = this.chatModels?.find((x) => x.id === id);
				if (!m) return;
				this.chatChecks[id] = 'checking';
				const result = checkOf('chat', await this.test(m.providerId, m.model));
				this.chatChecks[id] = { ...result, providerId: m.providerId, model: m.model };
			})
		);
	}
}
