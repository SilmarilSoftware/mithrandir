<script lang="ts">
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import EmptyState from '../shell/EmptyState.svelte';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';
	import Dialog from '../ui/Dialog.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';
	import Switch from '../ui/Switch.svelte';
	import { toast } from '../ui/toast.svelte.ts';

	type Snapshot = components['schemas']['ChatDebugSnapshotSummary'];

	let {
		enabled,
		snapshots,
		now = () => new Date()
	}: { enabled: boolean; snapshots: Snapshot[]; now?: () => Date } = $props();

	// svelte-ignore state_referenced_locally
	let on = $state(enabled);
	// svelte-ignore state_referenced_locally
	let list = $state(snapshots);
	let saving = $state(false);
	let failure = $state('');
	let deleting = $state<Record<string, boolean>>({});
	let confirmAll = $state(false);

	async function toggle(next: boolean) {
		saving = true;
		failure = '';
		const { data, error } = await api.PUT('/api/v1/admin/chat-debug', { body: { enabled: next } });
		saving = false;
		if (data) on = data.enabled;
		else failure = problemDetail(error, 'Could not change the Debug setting.');
	}

	async function remove(s: Snapshot) {
		deleting[s.id] = true;
		const { response, error } = await api.DELETE('/api/v1/admin/chat-debug/snapshots/{id}', {
			params: { path: { id: s.id } }
		});
		deleting[s.id] = false;
		// Gone already is what the person asked for.
		if (response.ok || response.status === 404) list = list.filter((x) => x.id !== s.id);
		else toast(problemDetail(error, 'Could not delete this snapshot.'), 'danger');
	}

	async function removeAll() {
		confirmAll = false;
		const { response, error } = await api.DELETE('/api/v1/admin/chat-debug/snapshots');
		if (response.ok) {
			list = [];
			toast('Deleted every debug snapshot.', 'success');
		} else toast(problemDetail(error, 'Could not delete the snapshots.'), 'danger');
	}

	const turns = (n: number) => `${n} ${n === 1 ? 'turn' : 'turns'}`;
</script>

<div class="flex flex-col gap-6">
	<Card>
		<div class="flex items-start justify-between gap-4">
			<div class="flex flex-col gap-1">
				<h3 class="font-semibold">Debug button in chat</h3>
				<p class="max-w-prose text-sm text-muted-fg">
					When on, each answer in your chats has a Debug button. It saves what the chat sent to the
					model so far: the prompt, the tools offered, the conversation and every model call with
					its tokens. Only you see your snapshots. They hold your chat and the titles in your
					library, never API keys or Plex tokens.
				</p>
			</div>
			<Switch checked={on} label="Debug button in chat" disabled={saving} onchange={toggle} />
		</div>
		{#if failure}<p role="alert" class="text-sm text-danger">{failure}</p>{/if}
	</Card>

	<section class="flex flex-col gap-3" aria-labelledby="snapshots-heading">
		<div class="flex flex-wrap items-center justify-between gap-2">
			<h3 id="snapshots-heading" class="font-semibold">Saved snapshots</h3>
			{#if list.length}
				<Button variant="outline" size="sm" onclick={() => (confirmAll = true)}>Delete all</Button>
			{/if}
		</div>
		{#if list.length === 0}
			<EmptyState title="No snapshots yet">
				{on
					? 'Press Debug under an answer in a chat to save one.'
					: 'Turn on the Debug button, then press it under an answer in a chat.'}
			</EmptyState>
		{:else}
			<List label="Snapshots">
				{#each list as s (s.id)}
					<ListItem label={s.title}>
						<a
							href={resolve(`settings/debug/snapshots/${s.id}`)}
							class="truncate font-medium hover:underline"
						>
							{s.title}
						</a>
						<span class="text-sm text-muted-fg">
							{turns(s.turnCount)} · saved <RelativeTime at={s.createdAt} {now} />
						</span>
						{#snippet actions()}
							<Button
								variant="ghost"
								size="sm"
								disabled={deleting[s.id]}
								aria-label={`Delete ${s.title}`}
								onclick={() => remove(s)}
							>
								Delete
							</Button>
						{/snippet}
					</ListItem>
				{/each}
			</List>
		{/if}
	</section>
</div>

<Dialog
	bind:open={confirmAll}
	title="Delete every snapshot?"
	description={`This deletes all ${list.length} of your debug snapshots. Your chats stay as they are.`}
>
	{#snippet footer()}
		<Button variant="outline" onclick={() => (confirmAll = false)}>Cancel</Button>
		<Button variant="danger" onclick={removeAll}>Delete all</Button>
	{/snippet}
</Dialog>
