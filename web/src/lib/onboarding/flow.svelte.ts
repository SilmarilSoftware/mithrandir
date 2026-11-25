import { api, problemDetail } from '$lib/api/client';
import type { components } from '$lib/api/schema';
import type { ModelSettings } from '$lib/components/models/settings.svelte';
import { setupSteps, type Step } from './steps';

type Server = components['schemas']['Server'];
type Library = components['schemas']['Library'];
type Sync = components['schemas']['ActiveSync'];
type Job = components['schemas']['Job'];

// SetupFlow is the state of the first-time setup page: the user's servers,
// their libraries and syncs and, for an admin, the model settings. The steps
// are derived from it, so a step is done as soon as the data says so.
export class SetupFlow {
	servers = $state<Server[]>([]);
	libraries = $state<Library[]>([]);
	syncs = $state<Sync[]>([]);
	/** Why the servers could not be listed (plex.tv is unreachable, say). */
	serverFailure = $state('');
	/** Why the last sync failed, until a new one starts. */
	syncFailure = $state('');
	/** The admin's model settings; null for a member. */
	readonly models: ModelSettings | null;

	readonly steps: Step[] = $derived.by(() =>
		setupSteps({
			connected: this.servers.filter((s) => s.connectionId !== null).length,
			libraries: this.libraries,
			syncing: this.syncs.length > 0,
			roles: this.models?.roles ?? null
		})
	);

	constructor(init: {
		servers: Server[];
		serverFailure: string;
		libraries: Library[];
		syncs: Sync[];
		models: ModelSettings | null;
	}) {
		this.servers = init.servers;
		this.serverFailure = init.serverFailure;
		this.libraries = init.libraries;
		this.syncs = init.syncs;
		this.models = init.models;
	}

	done(id: Step['id']): boolean {
		return this.steps.find((s) => s.id === id)?.done ?? false;
	}

	/** Records a server the user just connected; connecting starts its sync. */
	connected(machineIdentifier: string, connectionId: string): void {
		const server = this.servers.find((s) => s.machineIdentifier === machineIdentifier);
		if (server) server.connectionId = connectionId;
		this.syncFailure = '';
		void this.reload();
	}

	async loadServers(): Promise<void> {
		const { data, error } = await api.GET('/api/v1/servers');
		this.servers = data?.servers ?? [];
		this.serverFailure = data ? '' : problemDetail(error, 'Could not list your Plex servers.');
	}

	async reload(): Promise<void> {
		const { data } = await api.GET('/api/v1/libraries');
		if (!data) return;
		this.libraries = data.libraries ?? [];
		this.syncs = data.syncs ?? [];
	}

	/** Follows a job event from the live stream; only library syncs matter here. */
	onJob(job: Job): void {
		if (job.type !== 'plex.sync') return;
		if (job.status === 'failed') this.syncFailure = job.error || 'The library sync failed.';
		if (job.status === 'queued' || job.status === 'running') this.syncFailure = '';
		const sync = this.syncs.find((s) => s.job.id === job.id);
		if (sync && (job.status === 'queued' || job.status === 'running')) sync.job = job;
		else void this.reload();
	}

	/** Starts a sync again on every connected server; returns why it failed, or ''. */
	async retrySync(): Promise<string> {
		this.syncFailure = '';
		for (const server of this.servers) {
			if (!server.connectionId) continue;
			const { error } = await api.POST('/api/v1/connections/{id}/sync', {
				params: { path: { id: server.connectionId } }
			});
			if (error) return problemDetail(error, 'Could not start the sync.');
		}
		await this.reload();
		return '';
	}
}
