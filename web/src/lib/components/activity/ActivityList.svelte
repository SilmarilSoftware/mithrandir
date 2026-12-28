<script lang="ts">
	import { resolve } from '$app/paths';
	import {
		byDay,
		filmLines,
		mark,
		note,
		sentence,
		timeOfChange,
		type ActivityEntry
	} from '#lib/activity/activity.ts';
	import { api, problemDetail } from '#lib/api/client.ts';
	import { nouns } from '#lib/library/nouns.ts';
	import { subscribeJobs, type Job } from '#lib/events.ts';
	import { fullTime } from '#lib/time.ts';
	import EmptyState from '../shell/EmptyState.svelte';
	import Button from '../ui/Button.svelte';
	import { toast } from '../ui/toast.svelte';
	import ActivityMark from './ActivityMark.svelte';

	let {
		entries,
		next,
		libraries,
		mediaTypes = new Map(),
		now = () => new Date()
	}: {
		/** The newest changes, newest first. */
		entries: ActivityEntry[];
		/** The cursor for older changes; absent when there are none. */
		next?: string;
		/** Each library's name by ID, when the page should say which library; else empty. */
		libraries: Map<string, string>;
		/** Each library's media type by ID, for its words: movies or shows. */
		mediaTypes?: Map<string, string>;
		now?: () => Date;
	} = $props();

	// svelte-ignore state_referenced_locally
	let list = $state(entries);
	// svelte-ignore state_referenced_locally
	let cursor = $state(next);
	let loading = $state(false);
	let undoing = $state('');

	const page = 50;

	// replaced counts the refreshes that replaced the list, and reloads the
	// refreshes started, so a response read before the newest refresh never
	// lands on top of it: an older page after a refresh would follow a
	// cursor the refreshed list no longer ends at, and skip changes.
	let replaced = 0;
	let reloads = 0;

	// A request that never reaches the server rejects instead of returning
	// an error, so each one below also catches, and puts its button back.
	async function more() {
		const at = replaced;
		loading = true;
		try {
			const { data, error } = await api.GET('/api/v1/activity', {
				params: { query: { cursor, limit: page } }
			});
			if (at !== replaced) return;
			if (!data) {
				toast(problemDetail(error, 'Could not load older changes.'), 'danger');
				return;
			}
			list = [...list, ...(data.entries ?? [])];
			cursor = data.next;
		} catch {
			toast('Could not reach Mithrandir to load older changes.', 'danger');
		} finally {
			loading = false;
		}
	}

	// Reads the changes again, as many as are shown, so a new one appears
	// at the top without losing the older ones the person opened. The API
	// gives at most 100 a page, so it follows the cursor until it has as
	// many as the list holds. One that fails leaves the list as it is; the
	// next change refreshes it.
	async function reload() {
		const mine = ++reloads;
		const fresh: ActivityEntry[] = [];
		let after: string | undefined;
		let limit = Math.min(100, Math.max(page, list.length));
		try {
			for (;;) {
				const { data } = await api.GET('/api/v1/activity', {
					params: { query: { cursor: after, limit } }
				});
				if (!data || mine !== reloads) return;
				const got = data.entries ?? [];
				fresh.push(...got);
				after = data.next;
				limit = Math.min(100, list.length - fresh.length);
				if (!after || got.length === 0 || limit <= 0) break;
			}
			replaced++;
			list = fresh;
			cursor = after;
		} catch {
			// Kept as it is.
		}
	}

	async function undo(e: ActivityEntry) {
		if (!e.autoAdditionId) return;
		undoing = e.id;
		const film = e.addedFilms?.[0]?.title ?? `the ${nouns(mediaTypes.get(e.libraryId)).one}`;
		try {
			const { error, response } = await api.POST('/api/v1/auto-additions/{id}/undo', {
				params: { path: { id: e.autoAdditionId } }
			});
			if (response.ok) toast(`Taking “${film}” back out of “${e.title}”.`, 'success');
			else toast(problemDetail(error, 'Could not undo the addition.'), 'danger');
		} catch {
			toast('Could not reach Mithrandir to undo the addition.', 'danger');
		} finally {
			undoing = '';
		}
		void reload();
	}

	// Jobs that change collections and playlists, or turn a rule off.
	const changes = (job: Job) =>
		job.type.startsWith('output.') ||
		job.type === 'outputs.new_media' ||
		job.type.startsWith('plex.sync');

	function onjob(job: Job) {
		if ((job.status === 'succeeded' || job.status === 'failed') && changes(job)) void reload();
	}

	$effect(() => subscribeJobs(onjob, () => void reload()));

	const days = $derived(byDay(list, now()));
</script>

{#if list.length === 0}
	<EmptyState title="Nothing has changed yet">
		When Mithrandir adds a collection to Plex, adds a movie or show to one, or you change one, it
		shows up here.
	</EmptyState>
{:else}
	<div class="flex flex-col gap-8">
		{#each days as day, i (day.label)}
			<section aria-labelledby={`activity-day-${i}`} class="flex flex-col gap-2">
				<h3 id={`activity-day-${i}`} class="text-sm font-medium text-muted-fg">{day.label}</h3>
				<ul class="flex flex-col divide-y rounded-lg border bg-surface">
					{#each day.entries as e (e.id)}
						{const type = $derived(mediaTypes.get(e.libraryId))}
						{const quiet = $derived(
							[note(e, type), libraries.get(e.libraryId) ?? ''].filter(Boolean)
						)}
						<li class="flex items-start gap-3 px-4 py-3">
							<ActivityMark mark={mark(e)} />
							<div class="flex min-w-0 flex-1 flex-col gap-0.5">
								<p class="text-sm leading-6 break-words">
									{#each sentence(e, type) as part, j (j)}
										{#if part.role === 'output' && e.outputId}
											<a
												class="font-medium underline-offset-2 hover:underline"
												href={resolve(`collections/${e.outputId}`)}
											>
												{part.text}
											</a>
										{:else if part.role}
											<span class="font-medium">{part.text}</span>
										{:else}
											<span class="text-muted-fg">{part.text}</span>
										{/if}
									{/each}
								</p>
								{#each filmLines(e) as line (line.sign)}
									<p class="text-sm break-words text-muted-fg">
										<span
											aria-hidden="true"
											class={['font-semibold', line.sign === '+' ? 'text-accent' : 'text-fg']}
										>
											{line.sign}
										</span>
										{line.label ? `${line.label}: ` : ''}{line.text}
									</p>
								{/each}
								<p class="text-xs text-muted-fg">
									{quiet.map((q) => `${q} · `).join('')}<time
										datetime={e.at}
										title={fullTime(e.at)}
									>
										{timeOfChange(new Date(e.at), now())}
									</time>
								</p>
							</div>
							{#if e.autoAdditionId}
								<Button
									variant="ghost"
									size="sm"
									disabled={undoing === e.id}
									aria-label={`Undo adding ${e.addedFilms?.[0]?.title ?? `the ${nouns(type).one}`} to ${e.title}`}
									onclick={() => undo(e)}
								>
									Undo
								</Button>
							{/if}
						</li>
					{/each}
				</ul>
			</section>
		{/each}
		{#if cursor}
			<Button variant="outline" class="self-center" disabled={loading} onclick={more}>
				Show older changes
			</Button>
		{/if}
	</div>
{/if}
