import { describe, expect, it } from 'vitest';
import { customPreset, sortPresets, type Preset } from './settings.svelte';

const preset = (name: string, supported = true): Preset => ({
	...customPreset,
	id: name.toLowerCase().replace(/\W+/g, '-'),
	name,
	supported
});

describe('sortPresets', () => {
	it('orders by name ignoring case, with the catch-all last', () => {
		const shipped = [
			preset('OpenAI'),
			preset('OpenRouter'),
			preset('anthropic'),
			preset('Ollama'),
			preset('Voyage AI'),
			preset('Google Gemini', false)
		];
		const names = sortPresets([customPreset, ...shipped]).map((p) => p.name);
		expect(names).toEqual([
			'anthropic',
			'Google Gemini',
			'Ollama',
			'OpenAI',
			'OpenRouter',
			'Voyage AI',
			'Other OpenAI-compatible server'
		]);
	});

	it('leaves the list it was given alone', () => {
		const list = [preset('Ollama'), preset('Anthropic')];
		sortPresets(list);
		expect(list.map((p) => p.name)).toEqual(['Ollama', 'Anthropic']);
	});
});
