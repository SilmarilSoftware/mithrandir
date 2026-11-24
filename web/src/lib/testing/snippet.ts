import { createRawSnippet } from 'svelte';

/** A snippet that renders fixed HTML, for passing children to components in tests. */
export function html(markup: string) {
	return createRawSnippet(() => ({ render: () => markup }));
}
