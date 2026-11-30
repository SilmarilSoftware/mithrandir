<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '$lib/api/client';
	import {
		categorizing,
		jobLine,
		libraryBadge,
		nextSyncLine,
		readyForChat,
		type HomeLibrary
	} from '$lib/home/home';
	import { cn } from '$lib/utils';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import Progress from '../ui/Progress.svelte';

	// One library on Home: its state, what is running, and quick actions. A
	// library that is off is a dashed card an admin can turn on.
	let {
		lib,
		admin,
		now = () => new Date(),
		onchanged
	}: {
		lib: HomeLibrary;
		admin: boolean;
		now?: () => Date;
		/** Runs after an action queued work, so Home reloads its summary. */
		onchanged: () => void;
	} = $props();

	let busy = $state(false);
	let failure = $state('');

	const badge = $derived(libraryBadge(lib));
	const dot = {
		good: 'bg-success',
		working: 'bg-accent',
		problem: 'bg-danger',
		idle: 'bg-muted-fg'
	};
	const syncing = $derived(!!lib.jobs?.some((j) => j.type === 'plex.sync'));
	const nextSync = $derived(syncing ? '' : nextSyncLine(lib, now()));

	async function act(
		call: () => Promise<{ error?: unknown; response: Response }>,
		fallback: string
	) {
		[busy, failure] = [true, ''];
		const { error, response } = await call();
		busy = false;
		if (!response.ok) failure = problemDetail(error, fallback);
		onchanged();
	}

	const categorize = () =>
		act(
			() => api.POST('/api/v1/libraries/{id}/categorize', { params: { path: { id: lib.id } } }),
			'Could not start auto-categorize.'
		);
	const sync = () =>
		act(
			() =>
				api.POST('/api/v1/connections/{id}/sync', { params: { path: { id: lib.connectionId } } }),
			'Could not start a sync.'
		);
	const turnOn = () =>
		act(
			() =>
				api.PUT('/api/v1/admin/libraries/{id}', {
					params: { path: { id: lib.id } },
					body: { enabled: true }
				}),
			'Could not turn the library on.'
		);
	const action = 'rounded-[10px] bg-raised px-3.5 py-2 text-sm hover:bg-muted';
</script>

<article
	aria-label={lib.title}
	class={cn(
		'flex flex-col gap-4 rounded-[20px] border p-5',
		lib.enabled ? 'bg-surface' : 'border-dashed'
	)}
>
	<div class="flex items-start justify-between gap-3">
		<div class="flex min-w-0 flex-col gap-0.5">
			<h3 class="truncate text-xl font-semibold">{lib.title}</h3>
			<span class="text-sm text-muted-fg">
				{lib.serverName}{#if lib.enabled}&nbsp;· {lib.itemCount} films{/if}
			</span>
		</div>
		{#if lib.enabled}
			<span class="flex shrink-0 items-center gap-1.5 rounded-full bg-raised px-2.5 py-1 text-sm">
				<span aria-hidden="true" class={cn('size-2 rounded-full', dot[badge.tone])}></span>
				{badge.label}
			</span>
		{:else}
			<span class="shrink-0 rounded-full border px-2.5 py-1 text-sm text-muted-fg">
				Not organised yet
			</span>
		{/if}
	</div>

	{#if !lib.enabled}
		<p class="text-sm text-muted-fg">
			{admin
				? 'Turn it on and Mithrandir syncs it, gets it ready for chat and suggests its first collections.'
				: 'An admin can turn it on in Settings.'}
		</p>
	{:else}
		<dl class="grid grid-cols-3 gap-3">
			<div class="flex flex-col gap-1">
				<dt class="text-xs text-muted-fg">
					{lib.syncedAutomatically ? 'Synced automatically' : 'Synced'}
				</dt>
				<dd class="font-semibold">
					{#if lib.syncedAt}<RelativeTime at={lib.syncedAt} {now} />{:else}Never{/if}
				</dd>
			</div>
			<div class="flex flex-col gap-1">
				<dt class="text-xs text-muted-fg">Ready for chat</dt>
				<dd class="font-semibold">{readyForChat(lib)}</dd>
			</div>
			<div class="flex flex-col gap-1">
				<dt class="text-xs text-muted-fg">
					{lib.lastCategorize?.trigger === 'schedule'
						? 'Auto-categorized after sync'
						: 'Auto-categorized'}
				</dt>
				<dd class="font-semibold">
					{#if lib.lastCategorize}
						<RelativeTime at={lib.lastCategorize.finishedAt} {now} />
					{:else}<span class="text-sm font-normal text-muted-fg">
							Not auto-categorized yet
						</span>{/if}
				</dd>
			</div>
		</dl>
		{#if nextSync}<p class="text-sm text-muted-fg">{nextSync}</p>{/if}
		{#each lib.jobs ?? [] as job (job.id)}
			<div role="status" class="flex flex-col gap-1.5 text-sm">
				<span>{jobLine(job)}</span>
				{#if job.status === 'running' && job.progressTotal > 0}
					<Progress label={jobLine(job)} value={job.progressDone} max={job.progressTotal} />
				{/if}
			</div>
		{/each}
	{/if}

	{#if failure}<ErrorState message={failure} />{/if}

	<div class="mt-auto flex flex-wrap gap-2">
		{#if !lib.enabled}
			{#if admin}<Button onclick={turnOn} disabled={busy}>Turn on</Button>{/if}
		{:else}
			{#if admin}
				<button
					type="button"
					class={action}
					onclick={categorize}
					disabled={busy || categorizing(lib)}
				>
					Auto-categorize
				</button>
			{/if}
			<button type="button" class={action} onclick={sync} disabled={busy || syncing}>
				Sync now
			</button>
			<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- builds on a resolved path -->
			<a class={action} href={`${resolve('/chat')}?library=${encodeURIComponent(lib.id)}`}>
				Ask about it
			</a>
			<a
				class="px-3.5 py-2 text-sm text-muted-fg hover:text-fg"
				href={resolve(`/libraries/${lib.id}`)}
			>
				Browse
			</a>
		{/if}
	</div>
</article>
