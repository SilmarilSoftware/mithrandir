import { api, problemDetail } from '$lib/api/client';
import type { components } from '$lib/api/schema';

export type Provider = components['schemas']['ModelProvider'];
export type ProviderBody = components['schemas']['ModelProviderBody'];
export type ProviderType = Provider['type'];
export type Role = components['schemas']['ModelRole'];
export type TestResult = components['schemas']['TestModelProviderOutputBody'];
export type ModelList = components['schemas']['ProviderModelsOutputBody'];

export const providerTypes: { value: ProviderType; label: string; needsUrl: boolean }[] = [
	{ value: 'ollama', label: 'Ollama', needsUrl: true },
	{ value: 'openai_compatible', label: 'OpenAI-compatible', needsUrl: true },
	{ value: 'anthropic', label: 'Anthropic', needsUrl: false },
	{ value: 'google', label: 'Google', needsUrl: false }
];

export const roleLabels: Record<Role['role'], string> = {
	chat: 'Chat',
	categorize: 'Categorize',
	embed: 'Embed'
};

export const typeLabel = (t: ProviderType) => providerTypes.find((p) => p.value === t)?.label ?? t;

// Result of an action: the error message to show, or '' on success.
type Outcome = Promise<string>;

// The admin's providers and role assignments, shared by the settings page's
// components. Each action calls the API and updates the local copy on success.
export class ModelSettings {
	providers = $state<Provider[]>([]);
	roles = $state<Role[]>([]);
	// A plain cache, not state: nothing renders from it directly.
	private modelLists: Record<string, Promise<ModelList>> = {};

	constructor(providers: Provider[], roles: Role[]) {
		this.providers = providers;
		this.roles = roles;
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
		return '';
	}

	async remove(id: string): Outcome {
		const { error } = await api.DELETE('/api/v1/admin/model-providers/{id}', {
			params: { path: { id } }
		});
		if (error) return problemDetail(error, 'Could not delete the provider.');
		this.providers = this.providers.filter((p) => p.id !== id);
		return '';
	}

	async test(id: string, model: string): Promise<TestResult | string> {
		const { data, error } = await api.POST('/api/v1/admin/model-providers/{id}/test', {
			params: { path: { id } },
			body: { model }
		});
		return data ?? problemDetail(error, 'Could not run the test.');
	}

	// The host's models, fetched once per provider. A failure reads as "not
	// listable", so the admin can still type a model name.
	models(id: string): Promise<ModelList> {
		this.modelLists[id] ??= api
			.GET('/api/v1/admin/model-providers/{id}/models', { params: { path: { id } } })
			.then(({ data }) => data ?? { listable: false, models: [] });
		return this.modelLists[id];
	}

	async assign(role: Role['role'], providerId: string, model: string): Outcome {
		const { error } = await api.PUT('/api/v1/admin/model-roles/{role}', {
			params: { path: { role } },
			body: { providerId, model }
		});
		if (error) return problemDetail(error, 'Could not assign the model.');
		const i = this.roles.findIndex((r) => r.role === role);
		if (i >= 0) this.roles[i] = { role, providerId, model };
		return '';
	}
}
