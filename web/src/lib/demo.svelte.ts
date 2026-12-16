// The public demo's refusal: a change it keeps the same for everyone
// answers 403 with a detail that starts with demo_mode, and the app layout
// explains it in a pop-up instead of the caller's own error.

import { session } from '#lib/session.svelte.ts';

const code = 'demo_mode: ';

/** Where people get Mithrandir for their own Plex. */
export const projectURL = 'https://github.com/SilmarilSoftware/mithrandir';

/** The pop-up and the refusal it shows. */
export const demoRefusal = $state({ open: false, message: '' });

/** Whether an API problem detail is the public demo's refusal. */
export const isDemoRefusal = (detail: unknown): detail is string =>
	typeof detail === 'string' && detail.startsWith(code);

/** Opens the pop-up for a refusal's detail, written as a sentence. */
export function showDemoRefusal(detail: string): void {
	const message = detail.slice(code.length).trim();
	demoRefusal.message = message.charAt(0).toUpperCase() + message.slice(1) + '.';
	demoRefusal.open = true;
}

/** The refusal the API gives a chat message that is not a suggested question. */
export const demoChatRefusal = `${code}the demo's chat answers only the suggested questions`;

/**
 * Open in Plex on the public demo: its Plex server is pretend, so the link
 * explains that instead of opening Plex Web.
 */
export function openInPlex(e: MouseEvent): void {
	if (!session.demo) return;
	e.preventDefault();
	showDemoRefusal(`${code}the demo's Plex server is pretend, so there is nothing to open in Plex`);
}
