import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
	applyTheme,
	chooseTheme,
	followSystemTheme,
	resolveTheme,
	storedTheme,
	theme
} from './theme.svelte';

/** A stand-in for matchMedia whose answer the test flips. */
function fakeSystem(light: boolean) {
	const listeners = new Set<() => void>();
	const query = {
		get matches() {
			return light;
		},
		addEventListener: (_: string, fn: () => void) => listeners.add(fn),
		removeEventListener: (_: string, fn: () => void) => listeners.delete(fn)
	};
	vi.stubGlobal('matchMedia', () => query);
	return {
		set(next: boolean) {
			light = next;
			listeners.forEach((fn) => fn());
		},
		listeners
	};
}

describe('theme', () => {
	beforeEach(() => {
		localStorage.clear();
		theme.choice = 'system';
	});
	afterEach(() => {
		vi.unstubAllGlobals();
		delete document.documentElement.dataset.theme;
	});

	it('resolves a choice to the theme it shows', () => {
		expect(resolveTheme('light', false)).toBe('light');
		expect(resolveTheme('dark', true)).toBe('dark');
		expect(resolveTheme('system', true)).toBe('light');
		expect(resolveTheme('system', false)).toBe('dark');
	});

	it('reads Match system when nothing, or something unknown, is stored', () => {
		expect(storedTheme()).toBe('system');
		localStorage.setItem('mithrandir.theme', 'sepia');
		expect(storedTheme()).toBe('system');
		localStorage.setItem('mithrandir.theme', 'light');
		expect(storedTheme()).toBe('light');
	});

	it('applies and remembers a choice', () => {
		fakeSystem(false);
		chooseTheme('light');
		expect(document.documentElement.dataset.theme).toBe('light');
		expect(theme.choice).toBe('light');
		expect(storedTheme()).toBe('light');
		chooseTheme('dark');
		expect(document.documentElement.dataset.theme).toBe('dark');
	});

	it('follows the system only while the choice is Match system', () => {
		const system = fakeSystem(false);
		applyTheme();
		expect(document.documentElement.dataset.theme).toBe('dark');
		const stop = followSystemTheme();
		system.set(true);
		expect(document.documentElement.dataset.theme).toBe('light');
		chooseTheme('dark');
		system.set(false);
		system.set(true);
		expect(document.documentElement.dataset.theme).toBe('dark');
		stop();
		expect(system.listeners.size).toBe(0);
	});

	it('is dark when the browser cannot tell the system preference', () => {
		vi.stubGlobal('matchMedia', undefined);
		applyTheme();
		expect(document.documentElement.dataset.theme).toBe('dark');
		expect(followSystemTheme()).toBeTypeOf('function');
	});
});
