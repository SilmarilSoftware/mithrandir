import { describe, expect, it } from 'vitest';
import css from './app.css?raw';
import html from './app.html?raw';

// The Twilight palette from docs/specs/ui-redesign.md, Visual system.
const twilight: Record<string, string> = {
	bg: '#3a3140',
	surface: '#463c4d',
	raised: '#54495b',
	border: '#665a6b',
	fg: '#fbf6fa',
	'muted-fg': '#d4c8d2',
	accent: '#ff9585',
	'accent-fg': '#2a0a05',
	success: '#8fe3b9'
};

/** The custom properties declared in the first `:root { … }` block. */
function rootTokens(source: string): Map<string, string> {
	const block = source.match(/:root\s*\{([^}]*)\}/)?.[1] ?? '';
	const tokens = new Map<string, string>();
	for (const [, name, value] of block.matchAll(/--([\w-]+)\s*:\s*([^;]+);/g)) {
		tokens.set(name, value.trim().toLowerCase());
	}
	return tokens;
}

/** Follows `var(--x)` aliases to the hex value they end at. */
function resolve(tokens: Map<string, string>, name: string): string {
	let value = tokens.get(name);
	for (let i = 0; value?.startsWith('var('); i++) {
		if (i > 5) throw new Error(`alias loop at --${name}`);
		value = tokens.get(value.slice(6, -1));
	}
	if (!value || !/^#[0-9a-f]{6}$/.test(value)) throw new Error(`--${name} is not a hex colour`);
	return value;
}

function luminance(hex: string): number {
	const [r, g, b] = [1, 3, 5].map((i) => {
		const c = parseInt(hex.slice(i, i + 2), 16) / 255;
		return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
	});
	return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
	const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
	return (hi + 0.05) / (lo + 0.05);
}

describe('design tokens', () => {
	const tokens = rootTokens(css);

	it.each(Object.entries(twilight))('--%s is the Twilight value', (name, hex) => {
		expect(resolve(tokens, name)).toBe(hex);
	});

	it.each(['muted', 'primary', 'primary-fg', 'success-soft', 'danger', 'danger-soft', 'ring'])(
		'keeps the existing token --%s',
		(name) => {
			expect(() => resolve(tokens, name)).not.toThrow();
		}
	);

	it.each([
		['fg', 'bg'],
		['fg', 'surface'],
		['fg', 'raised'],
		['muted-fg', 'bg'],
		['muted-fg', 'surface'],
		['accent-fg', 'accent'],
		['primary-fg', 'primary'],
		['primary-fg', 'danger'],
		['danger', 'surface'],
		['danger', 'danger-soft'],
		['success', 'surface'],
		['success', 'success-soft']
	])('--%s on --%s passes 4.5:1', (text, fill) => {
		expect(contrast(resolve(tokens, text), resolve(tokens, fill))).toBeGreaterThanOrEqual(4.5);
	});

	it('is dark only', () => {
		expect(css).not.toMatch(/prefers-color-scheme/);
		expect(css).toMatch(/color-scheme:\s*dark;/);
		expect(html).toMatch(/<meta name="color-scheme" content="dark" \/>/);
	});

	it('bundles Inter and Inter Tight instead of loading them at runtime', () => {
		expect(css).toContain("@import '@fontsource-variable/inter'");
		expect(css).toContain("@import '@fontsource-variable/inter-tight'");
		expect(css + html).not.toMatch(/fonts\.(googleapis|gstatic)\.com/);
	});

	it('rounds controls 10 to 12px and cards 16 to 20px', () => {
		const px = (name: string) => parseFloat(tokens.get(name) ?? '') * 16;
		expect(px('radius-control')).toBeGreaterThanOrEqual(10);
		expect(px('radius-control')).toBeLessThanOrEqual(12);
		expect(px('radius-card')).toBeGreaterThanOrEqual(16);
		expect(px('radius-card')).toBeLessThanOrEqual(20);
	});
});
