import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { svelteTesting } from '@testing-library/svelte/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
	plugins: [
		tailwindcss(),
		sveltekit({
			preprocess: vitePreprocess(),
			// A static SPA embedded in the Go binary (internal/web). Every unknown
			// path falls back to index.html, which the Go server serves.
			adapter: adapter({
				pages: '../internal/web/dist',
				assets: '../internal/web/dist',
				fallback: 'index.html',
				strict: true
			}),

			// Hash-based CSP: SvelteKit hashes its own inline boot script into a
			// <meta http-equiv> policy, so no script runs without a hash. Styles
			// allow inline because Svelte and SvelteKit set style attributes (the
			// route announcer, transitions), which hashes cannot cover.
			csp: {
				mode: 'hash',
				directives: {
					'default-src': ['self'],
					'script-src': ['self'],
					'style-src': ['self', 'unsafe-inline'],
					'img-src': ['self', 'data:'],
					'font-src': ['self'],
					'connect-src': ['self'],
					'object-src': ['none'],
					'base-uri': ['self'],
					'form-action': ['self']
				}
			}
		}),
		svelteTesting()
	],
	server: {
		// `make dev` runs the Go server on 127.0.0.1:8080. The API and demo
		// mode's fake Plex sign-in page are served by Go; Vite serves the rest.
		proxy: {
			'/api': 'http://127.0.0.1:8080',
			'/demo': 'http://127.0.0.1:8080'
		}
	},
	test: {
		// Component and unit tests. They stub `fetch` at the edge and never
		// reach a network; end-to-end tests live in e2e/ and run under Playwright.
		include: ['src/**/*.test.ts'],
		// Lets src/app.css.test.ts read the tokens with `?raw`; Vitest
		// otherwise turns CSS imports into empty strings.
		css: { include: [/app\.css/] },
		environment: 'jsdom',
		setupFiles: ['src/test-setup.ts'],
		restoreMocks: true,
		unstubGlobals: true
	}
});
