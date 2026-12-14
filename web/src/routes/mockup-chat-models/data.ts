// Made-up data for the chat model mockups. Not for merge.

export type ChatModel = {
	id: string;
	/** The name people see in chat; the admin can change it. */
	name: string;
	/** A short line people see under the name; optional. */
	note: string;
	model: string;
	provider: string;
	local: boolean;
	isDefault?: boolean;
	health: { tone: 'good' | 'bad' | 'quiet'; text: string };
};

export const chatModels: ChatModel[] = [
	{
		id: 'sonnet',
		name: 'Claude Sonnet 5.5',
		note: 'Sharpest picks',
		model: 'claude-sonnet-5-5',
		provider: 'Anthropic',
		local: false,
		isDefault: true,
		health: { tone: 'good', text: 'Working' }
	},
	{
		id: 'qwen',
		name: 'Qwen3 8B',
		note: 'Quick answers',
		model: 'qwen3:8b',
		provider: 'Homelab Ollama',
		local: true,
		health: { tone: 'good', text: 'Working' }
	},
	{
		id: 'gpt',
		name: 'GPT-6.3 Astra',
		note: 'A second opinion',
		model: 'gpt-6.3-astra',
		provider: 'OpenAI',
		local: false,
		health: { tone: 'quiet', text: 'Not checked yet' }
	}
];

export const providers = [
	{
		id: 'anthropic',
		name: 'Anthropic',
		type: 'Anthropic',
		baseUrl: '',
		key: true,
		models: [
			'claude-sonnet-5-5',
			'claude-opus-5-5',
			'claude-haiku-5-5',
			'claude-fable-5-2',
			'claude-sonnet-5',
			'claude-haiku-5'
		]
	},
	{
		id: 'ollama',
		name: 'Homelab Ollama',
		type: 'Ollama',
		baseUrl: 'http://azeroth:11434',
		key: false,
		models: ['qwen3:8b', 'qwen3:1.7b', 'gemma4:12b', 'llama4:8b', 'qwen3-embedding:0.6b']
	},
	{
		id: 'openai',
		name: 'OpenAI',
		type: 'OpenAI-compatible',
		baseUrl: 'https://api.openai.com/v1',
		key: true,
		models: Array.from({ length: 41 }, (_, i) => `gpt-${i}`)
	}
];

export const dot = { good: 'bg-success', bad: 'bg-danger', quiet: 'bg-muted-fg' };
