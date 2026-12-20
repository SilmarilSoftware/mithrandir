import type { components } from '#lib/api/schema.js';
import { jobs, type ModelSettings } from '#lib/components/models/settings.svelte.ts';

type Library = components['schemas']['Library'];
type HomeLibrary = components['schemas']['HomeLibrary'];
type Role = components['schemas']['ModelRole'];

export type StepId = 'server' | 'libraries' | 'models' | 'first-look' | 'adopt' | 'webhook';
export type Step = {
	id: StepId;
	title: string;
	done: boolean;
	/**
	 * An optional step never holds setup up: it is left out of the "N of M
	 * steps done" count and opens by itself only before a needed step that is
	 * not done (see firstUndone). Like every step it is done
	 * by its data alone; skipping it is not remembered, because nothing needs
	 * to know.
	 */
	optional: boolean;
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
	/** The last check of each checked job's model. */
	checks?: ModelSettings['checks'];
	/** Each library's sync, index and categorize status, from the home summary. */
	home: HomeLibrary[];
	/** When the Plex webhook last received an event, for an admin; null for never. */
	webhookEventAt?: string | null;
	/**
	 * How many collections and playlists made in Plex the user could adopt in
	 * the libraries that are on; undefined until they are listed.
	 */
	adoptable?: number;
	/** Whether the user adopted or skipped in the adopt step during this visit. */
	adoptSeen?: boolean;
};

// Every role has a provider and a model, so chat and categorization can run.
export const modelsReady = (roles: Role[]): boolean =>
	roles.length > 0 && roles.every((r) => r.providerId && r.model);

// librariesSynced reports whether every library that is on has synced, so
// the collections and playlists made in Plex are listed.
export function librariesSynced(f: SetupFacts): boolean {
	const on = f.home.filter((l) => l.enabled);
	return !f.syncing && on.length > 0 && on.every((l) => l.syncedAt !== null);
}

// firstLookDone reports whether every library that is on has synced and
// indexed: nothing but an auto-categorize run is queued or running.
// Auto-categorizing is the admin's choice, so it is not required.
export function firstLookDone(f: SetupFacts): boolean {
	const busy = (l: HomeLibrary) => (l.jobs ?? []).some((j) => j.type !== 'proposals.categorize');
	return librariesSynced(f) && f.home.filter((l) => l.enabled).every((l) => !busy(l));
}

// adoptDone reports whether the adopt step is done: once the libraries have
// synced, when nothing made in Plex is left to adopt, or once the user
// adopted or skipped during this visit. Nothing is stored, so a reload
// forgets a skip; the step is optional, so that never holds setup up.
export const adoptDone = (f: SetupFacts): boolean =>
	librariesSynced(f) && (!!f.adoptSeen || f.adoptable === 0);

// setupSteps lists first-time setup in order, each with whether it is done.
// Admins also pick the libraries and the AI model, which are instance-wide.
// An admin's libraries start off and only the admin turns them on, by
// confirming the library step or in Settings, so the step is done once one
// is on. Before First look, everyone gets the optional step that offers to
// adopt the collections and playlists they already made in Plex, so they
// are managed before a first auto-categorize run. An
// admin's last step, the Plex webhook, is optional and done once Plex has
// sent it an event.
export function setupSteps(f: SetupFacts): Step[] {
	const admin = f.roles !== null;
	const step = (
		id: StepId,
		title: string,
		done: boolean,
		blocker: string,
		optional = false
	): Step => ({
		id,
		title,
		done,
		optional,
		blocker: done ? '' : blocker
	});
	const steps: Step[] = [
		step('server', 'Connect your Plex server', f.connected > 0, 'Connect a server to continue.')
	];
	if (admin) {
		steps.push(
			step(
				'libraries',
				'Pick the libraries to organize',
				f.libraries.some((l) => l.enabled),
				'Turn on at least one library to continue.'
			),
			step(
				'models',
				'Choose an AI model',
				modelsReady(f.roles ?? []) && !checksPending(f.checks ?? {}),
				modelsBlocker(f.roles ?? [], f.checks ?? {})
			)
		);
	}
	steps.push(
		step('adopt', 'Your collections and playlists in Plex', adoptDone(f), '', true),
		step(
			'first-look',
			'First look',
			firstLookDone(f),
			'Continue once your libraries have synced and indexed.'
		)
	);
	if (admin) {
		steps.push(
			step('webhook', 'Get new movies and shows right away', !!f.webhookEventAt, '', true)
		);
	}
	return steps;
}

// countDone counts the steps setup needs and how many of them are done.
// Optional steps are left out, done or not, so they never count against the
// user.
export function countDone(steps: Step[]): { done: number; total: number } {
	const needed = steps.filter((s) => !s.optional);
	return { done: needed.filter((s) => s.done).length, total: needed.length };
}

// Whether a job's check is running or failed: done means working, so the
// models step waits for it. A check that has not run does not hold it up.
const checksPending = (checks: ModelSettings['checks']) =>
	Object.values(checks).some((c) => c === 'checking' || !c.ok);

const names = (labels: string[]) =>
	labels.length === 1 ? labels[0] : `${labels.slice(0, -1).join(', ')} and ${labels.at(-1)}`;

// modelsBlocker names the jobs that still need a provider and a model, then
// the ones whose check is running or failed, with the reason.
function modelsBlocker(roles: Role[], checks: ModelSettings['checks']): string {
	const missing = roles.filter((r) => !r.providerId || !r.model).map((r) => jobs[r.role].label);
	if (!roles.length) return 'Add a provider to continue.';
	if (missing.length) return `Pick a provider and a model for ${names(missing)} to continue.`;
	const entries = Object.entries(checks) as [keyof typeof jobs, (typeof checks)['chat']][];
	if (entries.some(([, c]) => c === 'checking')) return 'Checking the models…';
	const failed = entries.flatMap(([role, c]) =>
		typeof c === 'object' && !c.ok ? [{ role, c }] : []
	);
	if (!failed.length) return '';
	const verb = failed.length === 1 ? "isn't" : "aren't";
	const reasons = new Set(failed.map((f) => f.c.reason));
	const why = reasons.size === 1 ? `: ${failed[0].c.reason}` : '. See each job above.';
	return `${names(failed.map((f) => jobs[f.role].label))} ${verb} working${why}`;
}

// The step to show open when the page loads: the first one not done, or null
// once every needed step is. An optional step opens by itself only when it
// comes before a needed step not done yet, so adopting is offered before
// First look, and the optional steps after the last needed one never open
// by themselves.
export function firstUndone(steps: Step[]): StepId | null {
	const needed = steps.findIndex((s) => !s.done && !s.optional);
	if (needed < 0) return null;
	return steps.slice(0, needed + 1).find((s) => !s.done)?.id ?? null;
}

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
