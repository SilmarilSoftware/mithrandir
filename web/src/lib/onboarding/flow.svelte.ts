import { api, problemDetail } from '#lib/api/client.ts';
import type { components } from '#lib/api/schema.js';
import type { ModelSettings } from '#lib/components/models/settings.svelte.ts';
import { librariesSynced, setupSteps, type SetupFacts, type Step } from './steps';

type Server = components['schemas']['Server'];
type Library = components['schemas']['Library'];
type Sync = components['schemas']['ActiveSync'];
type Job = components['schemas']['Job'];
type HomeLibrary = components['schemas']['HomeLibrary'];
type Webhook = components['schemas']['PlexWebhookStatus'];
type Adoptable = components['schemas']['LibraryAdoptable'];

// The jobs the last step follows; other job events leave the page alone.
const followed = new Set(['plex.sync', 'index.library', 'proposals.categorize']);

// SetupFlow is the state of the first-time setup page: the user's servers,
// their libraries, syncs and each library's status from the home summary
// and, for an admin, the model settings. The steps
// are derived from it, so a step is done as soon as the data says so.
export class SetupFlow {
	servers = $state<Server[]>([]);
	libraries = $state<Library[]>([]);
	syncs = $state<Sync[]>([]);
	home = $state<HomeLibrary[]>([]);
	/** Why the servers could not be listed (plex.tv is unreachable, say). */
	serverFailure = $state('');
	/** Why the last sync failed, until a new one starts. */
	syncFailure = $state('');
	/** The admin's model settings; null for a member. */
	readonly models: ModelSettings | null;
	/** The instance's Plex webhook as an admin sees it; null until it loads, and for a member. */
	webhook = $state<Webhook | null>(null);
	/** Why the webhook could not be loaded or made. */
	webhookFailure = $state('');
	/** What the user made in Plex and could adopt, in every library; null until listed. */
	adoptableRows = $state<Adoptable[] | null>(null);
	/** Why that could not be listed. */
	adoptableFailure = $state('');
	/** Whether that list is being read now. */
	adoptableLoading = $state(false);
	/** Whether the user adopted or skipped in the adopt step; forgotten on reload. */
	adoptSeen = $state(false);

	/** What the user could adopt in the libraries that are on, or null until listed. */
	readonly adoptable: Adoptable[] | null = $derived.by(() => {
		if (!this.adoptableRows) return null;
		const on = this.libraries.filter((l) => l.enabled).map((l) => l.id);
		return this.adoptableRows.filter((a) => on.includes(a.libraryId));
	});

	readonly facts: SetupFacts = $derived.by(() => ({
		connected: this.servers.filter((s) => s.connectionId !== null).length,
		libraries: this.libraries,
		syncing: this.syncs.length > 0,
		roles: this.models?.roles ?? null,
		checks: this.models?.checks,
		home: this.home,
		webhookEventAt: this.webhook?.lastEventAt ?? null,
		adoptable: this.adoptable?.length,
		adoptSeen: this.adoptSeen
	}));

	readonly steps: Step[] = $derived(setupSteps(this.facts));

	/** Whether every library that is on has synced, so what was made in Plex is listed. */
	readonly synced: boolean = $derived(librariesSynced(this.facts));

	constructor(init: {
		servers: Server[];
		serverFailure: string;
		libraries: Library[];
		syncs: Sync[];
		home: HomeLibrary[];
		models: ModelSettings | null;
		webhook?: Webhook | null;
		adoptable?: Adoptable[] | null;
	}) {
		this.servers = init.servers;
		this.serverFailure = init.serverFailure;
		this.libraries = init.libraries;
		this.syncs = init.syncs;
		this.home = init.home;
		this.models = init.models;
		this.webhook = init.webhook ?? null;
		this.adoptableRows = init.adoptable ?? null;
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
		const [libraries, home] = await Promise.all([
			api.GET('/api/v1/libraries'),
			api.GET('/api/v1/home')
		]);
		if (libraries.data) {
			this.libraries = libraries.data.libraries ?? [];
			this.syncs = libraries.data.syncs ?? [];
		}
		if (home.data) this.home = home.data.libraries ?? [];
	}

	/** Follows a job event from the live stream: syncs, indexing and categorize runs. */
	onJob(job: Job): void {
		if (!followed.has(job.type)) return;
		const live = job.status === 'queued' || job.status === 'running';
		if (job.type === 'plex.sync') {
			if (job.status === 'failed') this.syncFailure = job.error || 'The library sync failed.';
			if (live) this.syncFailure = '';
		}
		// Progress updates the job where it shows; a job that starts or ends reloads.
		const shows = (j: Job) => j.id === job.id;
		const shown =
			this.syncs.some((s) => shows(s.job)) || this.home.some((l) => (l.jobs ?? []).some(shows));
		if (!live || !shown) {
			void this.reload();
			return;
		}
		for (const s of this.syncs) if (shows(s.job)) s.job = job;
		for (const l of this.home) l.jobs = (l.jobs ?? []).map((j) => (shows(j) ? job : j));
	}

	/** Turns a library on or off; returns why it failed, or ''. */
	async setEnabled(id: string, enabled: boolean): Promise<string> {
		const { data, error } = await api.PUT('/api/v1/admin/libraries/{id}', {
			params: { path: { id } },
			body: { enabled }
		});
		if (!data) return problemDetail(error, 'Could not change the library.');
		const lib = this.libraries.find((l) => l.id === id);
		if (lib) lib.enabled = data.enabled;
		await this.reload();
		return '';
	}

	/** Queues an auto-categorize run of a library; returns why it failed, or ''. */
	async categorize(id: string): Promise<string> {
		const { error } = await api.POST('/api/v1/libraries/{id}/categorize', {
			params: { path: { id } }
		});
		if (error) return problemDetail(error, 'Could not start auto-categorize.');
		await this.reload();
		return '';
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

	/** Lists again what the user made in Plex and could adopt, as the last syncs saw it. */
	async loadAdoptable(): Promise<void> {
		this.adoptableLoading = true;
		const { data, error } = await api.GET('/api/v1/outputs/adoptable');
		this.adoptableLoading = false;
		if (data) this.adoptableRows = data.adoptable ?? [];
		this.adoptableFailure = data
			? ''
			: problemDetail(error, 'Could not list your collections and playlists in Plex.');
	}

	/**
	 * Adopts one collection or playlist made in Plex; returns why it failed,
	 * or ''. It reads Plex once and writes nothing there.
	 */
	async adopt(a: Adoptable): Promise<string> {
		const { data, error } = await api.POST('/api/v1/libraries/{id}/outputs', {
			params: { path: { id: a.libraryId } },
			body: { kind: a.kind, ratingKey: a.ratingKey }
		});
		return data ? '' : problemDetail(error, `Could not adopt “${a.title}”.`);
	}

	/** Reads the Plex webhook again, to see whether Plex has sent an event. */
	async loadWebhook(): Promise<void> {
		const { data, error } = await api.GET('/api/v1/admin/plex-webhook');
		if (data) this.webhook = data;
		this.webhookFailure = data ? '' : problemDetail(error, 'Could not load the Plex webhook.');
	}

	/**
	 * Makes the webhook URL when there is none yet. It never rotates a URL
	 * that exists, which would stop the one in Plex working.
	 */
	async makeWebhook(): Promise<void> {
		if (!this.webhook) await this.loadWebhook();
		if (!this.webhook || this.webhook.path) return;
		const { data, error } = await api.POST('/api/v1/admin/plex-webhook/rotate');
		if (data) this.webhook = data;
		this.webhookFailure = data ? '' : problemDetail(error, 'Could not make a webhook URL.');
	}
}
