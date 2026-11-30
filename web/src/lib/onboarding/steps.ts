import type { components } from '$lib/api/schema';
import { jobs } from '$lib/components/models/settings.svelte';

type Library = components['schemas']['Library'];
type HomeLibrary = components['schemas']['HomeLibrary'];
type Role = components['schemas']['ModelRole'];

export type StepId = 'server' | 'libraries' | 'models' | 'first-look';
export type Step = {
	id: StepId;
	title: string;
	done: boolean;
	/** Why the step's Continue is off, in one line; '' once the step is done. */
	blocker: string;
};

// What first-time setup looks at, all of it already loaded from the API.
export type SetupFacts = {
	/** How many Plex servers the user has connected. */
	connected: number;
	libraries: Library[];
	/** Whether a library sync is queued or running. */
	syncing: boolean;
	/** The model roles, or null for a member, who has no model step. */
	roles: Role[] | null;
	/** Each library's sync, index and categorize status, from the home summary. */
	home: HomeLibrary[];
};

// Every role has a provider and a model, so chat and categorization can run.
export const modelsReady = (roles: Role[]): boolean =>
	roles.length > 0 && roles.every((r) => r.providerId && r.model);

// firstLookDone reports whether every library that is on has synced and has
// nothing queued or running, and, for an admin, has been auto-categorized once.
export function firstLookDone(f: SetupFacts): boolean {
	const on = f.home.filter((l) => l.enabled);
	return (
		!f.syncing &&
		on.length > 0 &&
		on.every(
			(l) =>
				l.syncedAt !== null &&
				!(l.jobs ?? []).length &&
				(f.roles === null || l.lastCategorize !== undefined)
		)
	);
}

// setupSteps lists first-time setup in order, each with whether it is done.
// Admins also pick the libraries and the AI model, which are instance-wide.
// An admin's libraries start off and only the admin turns them on, by
// confirming the library step or in Settings, so the step is done once one
// is on.
export function setupSteps(f: SetupFacts): Step[] {
	const admin = f.roles !== null;
	const step = (id: StepId, title: string, done: boolean, blocker: string): Step => ({
		id,
		title,
		done,
		blocker: done ? '' : blocker
	});
	const steps: Step[] = [
		step('server', 'Connect your Plex server', f.connected > 0, 'Connect a server to continue.')
	];
	if (admin) {
		steps.push(
			step(
				'libraries',
				'Pick the libraries to organise',
				f.libraries.some((l) => l.enabled),
				'Turn on at least one library to continue.'
			),
			step('models', 'Choose an AI model', modelsReady(f.roles ?? []), modelsBlocker(f.roles ?? []))
		);
	}
	steps.push(step('first-look', 'First look', firstLookDone(f), ''));
	return steps;
}

// modelsBlocker names the jobs that still need a provider and a model.
function modelsBlocker(roles: Role[]): string {
	const missing = roles.filter((r) => !r.providerId || !r.model).map((r) => jobs[r.role].label);
	if (!missing.length) return 'Add a provider to continue.';
	const names =
		missing.length === 1 ? missing[0] : `${missing.slice(0, -1).join(', ')} and ${missing.at(-1)}`;
	return `Pick a provider and a model for ${names} to continue.`;
}

// The step to show open when the page loads: the first one not done, or null
// when all are.
export const firstUndone = (steps: Step[]): StepId | null => steps.find((s) => !s.done)?.id ?? null;

// What the user pressed on the setup page: a step's Continue, or its header.
export type SetupPress = { continue: StepId } | { toggle: StepId };

// openAfter returns the step to show open after the user presses something.
// Nothing else moves the open step: a step getting done by its data only turns
// its tick green and turns on its Continue, so the user moves on when ready.
// Continue opens the step after the pressed one (the last step has none); a
// header opens its step, or closes it when it is the open one.
export function openAfter(steps: Step[], open: StepId | null, press: SetupPress): StepId | null {
	if ('toggle' in press) return open === press.toggle ? null : press.toggle;
	const i = steps.findIndex((s) => s.id === press.continue);
	return i >= 0 ? (steps[i + 1]?.id ?? null) : open;
}

// Whether a step has a Continue: every step but the last.
export const hasNext = (steps: Step[], id: StepId): boolean =>
	steps.findIndex((s) => s.id === id) < steps.length - 1;
