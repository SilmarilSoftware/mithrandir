import js from '@eslint/js';
import prettier from 'eslint-config-prettier';
import svelte from 'eslint-plugin-svelte';
import globals from 'globals';
import ts from 'typescript-eslint';
import { loadConfig } from '@sveltejs/load-config';

const svelteConfig = (await loadConfig('./', { traverse: false }))?.config;

export default ts.config(
	js.configs.recommended,
	...ts.configs.recommended,
	...svelte.configs.recommended,
	prettier,
	...svelte.configs.prettier,
	{
		languageOptions: { globals: { ...globals.browser } }
	},
	{
		files: ['**/*.svelte', '**/*.svelte.ts', '**/*.svelte.js'],
		languageOptions: {
			parserOptions: {
				projectService: true,
				extraFileExtensions: ['.svelte'],
				parser: ts.parser,
				svelteConfig
			}
		}
	},
	{
		// End-to-end tests run against the real binary and its fakes. They must
		// never intercept or mock network requests.
		files: ['e2e/**/*.ts'],
		languageOptions: { globals: { ...globals.node } },
		rules: {
			'no-restricted-syntax': [
				'error',
				{
					selector:
						'MemberExpression[property.name=/^(route|routeFromHAR|routeWebSocket|unroute|unrouteAll)$/]',
					message: 'e2e tests must not intercept or mock network requests.'
				}
			]
		}
	},
	{
		ignores: [
			'test-results/',
			'playwright-report/',
			'.svelte-kit/',
			'build/',
			'node_modules/',
			'src/lib/api/schema.d.ts'
		]
	}
);
