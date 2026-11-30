import type { components } from '$lib/api/schema';

type Library = components['schemas']['Library'];
type HomeLibrary = components['schemas']['HomeLibrary'];
type Role = components['schemas']['ModelRole'];

export type StepId = 'server' | 'libraries' | 'models' | 'first-look';
export type Step = { id: StepId; title: string; done: boolean };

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
	const steps: Step[] = [
		{ id: 'server', title: 'Connect your Plex server', done: f.connected > 0 }
	];
	if (admin) {
		steps.push(
			{
				id: 'libraries',
				title: 'Pick the libraries to organise',
				done: f.libraries.some((l) => l.enabled)
			},
			{ id: 'models', title: 'Choose an AI model', done: modelsReady(f.roles ?? []) }
		);
	}
	steps.push({ id: 'first-look', title: 'First look', done: firstLookDone(f) });
	return steps;
}

// The step to show open: the first one not done, or null when all are.
export const firstUndone = (steps: Step[]): StepId | null => steps.find((s) => !s.done)?.id ?? null;
