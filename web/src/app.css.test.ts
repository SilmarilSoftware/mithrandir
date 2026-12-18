import { describe, expect, it } from 'vitest';
import css from './app.css?raw';
import html from './app.html?raw';

// The two palettes: Twilight (dark) and Linen (light).
const twilight: Record<string, string> = {
	bg: '#3a3140',
	sun: '#fff1c8',
	horizon: '#ffb482',
	dusk: '#be6875',
	silhouette: '#221c30',
	surface: '#463c4d',
	raised: '#54495b',
	border: '#665a6b',
	fg: '#fbf6fa',
	'muted-fg': '#d4c8d2',
	accent: '#ff9585',
	'accent-fg': '#2a0a05',
	success: '#8fe3b9',
	'chart-1': '#ea7363',
	'chart-2': '#31ae9d',
	'chart-3': '#c49124',
	'chart-4': '#9c86ed',
	'chart-other': '#998d96'
};
const linen: Record<string, string> = {
	bg: '#f4eee6',
	sun: '#fffcde',
	horizon: '#ffae71',
	dusk: '#dc8170',
	silhouette: '#533745',
	surface: '#fffcf7',
	raised: '#e9e0d4',
	border: '#d8cbba',
	fg: '#2b2126',
	'muted-fg': '#675a5c',
	accent: '#c0402c',
	'accent-fg': '#ffffff',
	success: '#1a6e44',
	'chart-1': '#c0402c',
	'chart-2': '#0f8f80',
	'chart-3': '#b07a00',
	'chart-4': '#6a4ce2',
	'chart-other': '#968a82'
};

/** The custom properties declared in the first block for selector. */
function rootTokens(source: string, selector = ':root'): Map<string, string> {
	const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
	const block = source.match(new RegExp(`(?:^|\\n)${escaped}\\s*\\{([^}]*)\\}`))?.[1] ?? '';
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

const pairs = [
	['fg', 'bg'],
	['fg', 'surface'],
	['fg', 'raised'],
	['muted-fg', 'bg'],
	['muted-fg', 'surface'],
	['muted-fg', 'raised'],
	['accent-fg', 'accent'],
	['primary-fg', 'primary'],
	['primary-fg', 'danger'],
	['danger', 'surface'],
	['danger', 'danger-soft'],
	['success', 'surface'],
	['success', 'success-soft']
];

describe('design tokens', () => {
	const dark = rootTokens(css);
	// The light block sets only colors; everything else, and the older names
	// that alias them, come from :root.
	const lightTokens = new Map([...dark, ...rootTokens(css, ":root[data-theme='light']")]);
	const themes = [
		['Twilight', dark, twilight],
		['Linen', lightTokens, linen]
	] as const;

	describe.each(themes)('%s', (_, tokens, palette) => {
		it.each(Object.entries(palette))('--%s is the palette value', (name, hex) => {
			expect(resolve(tokens, name)).toBe(hex);
		});

		it.each(['muted', 'primary', 'primary-fg', 'success-soft', 'danger', 'danger-soft', 'ring'])(
			'keeps the existing token --%s',
			(name) => {
				expect(() => resolve(tokens, name)).not.toThrow();
			}
		);

		it.each(pairs)('--%s on --%s passes 4.5:1', (text, fill) => {
			expect(contrast(resolve(tokens, text), resolve(tokens, fill))).toBeGreaterThanOrEqual(4.5);
		});

		// Chart marks carry no text, so they need 3:1 against the card behind them.
		it.each(['chart-1', 'chart-2', 'chart-3', 'chart-4', 'chart-other'])(
			'--%s on --surface passes 3:1',
			(mark) => {
				expect(contrast(resolve(tokens, mark), resolve(tokens, 'surface'))).toBeGreaterThanOrEqual(
					3
				);
			}
		);
	});

	it('is dark by default and light under data-theme, set before the first paint', () => {
		expect(css).not.toMatch(/prefers-color-scheme/);
		expect(css).toMatch(/:root\s*\{\s*color-scheme:\s*dark;/);
		expect(css).toMatch(/:root\[data-theme='light'\]\s*\{\s*color-scheme:\s*light;/);
		expect(html).toMatch(/<meta name="color-scheme" content="dark light" \/>/);
		expect(html.indexOf('<script src="/theme.js"></script>')).toBeGreaterThan(-1);
		expect(html.indexOf('/theme.js')).toBeLessThan(html.indexOf('%sveltekit.head%'));
	});

	it('shows the hand cursor on every enabled button', () => {
		expect(css).toMatch(
			/button:not\(:disabled\),\s*\[role='button'\]:not\(\[aria-disabled='true'\]\)\s*\{\s*cursor:\s*pointer;/
		);
	});

	it('bundles Inter and Inter Tight instead of loading them at runtime', () => {
		expect(css).toContain("@import '@fontsource-variable/inter'");
		expect(css).toContain("@import '@fontsource-variable/inter-tight'");
		expect(css + html).not.toMatch(/fonts\.(googleapis|gstatic)\.com/);
	});

	it('rounds controls 10 to 12px and cards 16 to 20px', () => {
		const px = (name: string) => parseFloat(dark.get(name) ?? '') * 16;
		expect(px('radius-control')).toBeGreaterThanOrEqual(10);
		expect(px('radius-control')).toBeLessThanOrEqual(12);
		expect(px('radius-card')).toBeGreaterThanOrEqual(16);
		expect(px('radius-card')).toBeLessThanOrEqual(20);
	});
});
