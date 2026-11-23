import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';

/** @type {import('@sveltejs/kit').Config} */
const config = {
	preprocess: vitePreprocess(),
	kit: {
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
	}
};

export default config;
