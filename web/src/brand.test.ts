import { describe, expect, it } from 'vitest';
import html from './app.html?raw';
import manifest from '../static/brand/manifest.json';

// Every icon the page and the manifest point at ships in static/brand.
const shipped = import.meta.glob('../static/brand/*', { query: '?url', import: 'default' });
const exists = (href: string) => `../static${href}` in shipped;

describe('brand icons', () => {
	it('links the favicons, the home-screen icon and the manifest from app.html', () => {
		const hrefs = [...html.matchAll(/<link rel="[^"]+" href="([^"]+)"/g)].map((m) => m[1]);
		expect(hrefs).toEqual([
			'/brand/favicon.ico',
			'/brand/favicon.svg',
			'/brand/apple-touch-icon.png',
			'/brand/manifest.json'
		]);
		for (const href of hrefs) expect(exists(href), href).toBe(true);
	});

	it('lists the 192 and 512 app icons in the manifest', () => {
		expect(manifest.icons.map((i) => i.sizes)).toEqual(['192x192', '512x512']);
		for (const icon of manifest.icons) expect(exists(icon.src), icon.src).toBe(true);
	});
});
