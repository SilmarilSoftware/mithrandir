import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { svelteTesting } from '@testing-library/svelte/vite';
import { defineConfig } from 'vitest/config';

export default defineConfig({
	plugins: [tailwindcss(), sveltekit(), svelteTesting()],
	server: {
		// `pnpm dev` talks to a locally running `mithrandir --demo`.
		proxy: { '/api': 'http://127.0.0.1:8080' }
	},
	test: {
		// Component and unit tests. They stub `fetch` at the edge and never
		// reach a network; end-to-end tests live in e2e/ and run under Playwright.
		include: ['src/**/*.test.ts'],
		environment: 'jsdom',
		setupFiles: ['src/test-setup.ts'],
		restoreMocks: true,
		unstubGlobals: true
	}
});
