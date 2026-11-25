import type { components } from '$lib/api/schema';

type Library = components['schemas']['Library'];
type Role = components['schemas']['ModelRole'];

export type StepId = 'server' | 'libraries' | 'models';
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
};

// Every role has a provider and a model, so chat and categorization can run.
export const modelsReady = (roles: Role[]): boolean =>
	roles.length > 0 && roles.every((r) => r.providerId && r.model);

// setupSteps lists first-time setup in order, each with whether it is done.
// Admins also pick the AI model, which is instance-wide.
export function setupSteps(f: SetupFacts): Step[] {
	const steps: Step[] = [
		{ id: 'server', title: 'Connect your Plex server', done: f.connected > 0 },
		{
			id: 'libraries',
			title: 'Sync your movies',
			done: !f.syncing && f.libraries.some((l) => l.syncedAt !== null)
		}
	];
	if (f.roles)
		steps.push({ id: 'models', title: 'Choose an AI model', done: modelsReady(f.roles) });
	return steps;
}

// The step to show open: the first one not done, or null when all are.
export const firstUndone = (steps: Step[]): StepId | null => steps.find((s) => !s.done)?.id ?? null;
