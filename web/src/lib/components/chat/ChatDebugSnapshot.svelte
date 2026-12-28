<script lang="ts">
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { copyText } from '#lib/clipboard.ts';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import PageHeader from '../shell/PageHeader.svelte';
	import Button from '../ui/Button.svelte';
	import { toast } from '../ui/toast.svelte.ts';
	import TurnDebug from './TurnDebug.svelte';

	type Snapshot = components['schemas']['ChatDebugSnapshotOutputBody'];

	let { snapshot, now = () => new Date() }: { snapshot: Snapshot; now?: () => Date } = $props();

	let copied = $state(false);
	// Shown, selected, when the browser would not copy.
	let manual = $state(false);
	let deleting = $state(false);

	const turns = $derived(snapshot.turns ?? []);

	async function copy() {
		copied = await copyText(snapshot.text);
		manual = !copied;
		if (copied) setTimeout(() => (copied = false), 2000);
	}

	async function remove() {
		deleting = true;
		const { response, error } = await api.DELETE('/api/v1/admin/chat-debug/snapshots/{id}', {
			params: { path: { id: snapshot.id } }
		});
		deleting = false;
		if (response.ok || response.status === 404) {
			toast(`Deleted the snapshot of “${snapshot.title}”.`, 'success');
			await goto(resolve('settings/debug'));
		} else toast(problemDetail(error, 'Could not delete this snapshot.'), 'danger');
	}
</script>

<PageHeader title={snapshot.title}>
	{#snippet actions()}
		<Button onclick={copy}>{copied ? 'Copied' : 'Copy all as text'}</Button>
		<Button variant="outline" disabled={deleting} onclick={remove}>Delete</Button>
	{/snippet}
</PageHeader>
<p class="-mt-4 mb-6 text-sm text-muted-fg">
	{turns.length}
	{turns.length === 1 ? 'turn' : 'turns'} · saved <RelativeTime
		at={snapshot.createdAt}
		{now}
	/>{#if snapshot.model}{` · ${snapshot.model}`}{/if}
</p>
{#if manual}
	<div class="mb-6 flex flex-col gap-2">
		<p role="alert" class="text-sm text-muted-fg">
			This browser would not copy. Select the text below and copy it yourself.
		</p>
		<textarea
			readonly
			aria-label="Snapshot as text"
			class="h-64 w-full rounded-md border bg-surface p-3 font-mono text-xs"
			value={snapshot.text}></textarea>
	</div>
{/if}

<ol class="flex flex-col gap-8" aria-label="Turns">
	{#each turns as t, i (t.messageId)}
		{const last = $derived(i === turns.length - 1)}
		<li class="flex flex-col gap-3" aria-label={`Turn ${i + 1}`}>
			<h3 class="font-semibold">
				Turn {i + 1} of {turns.length}
				<span class="font-normal text-muted-fg">· {t.asked}</span>
			</h3>
			{#if t.debug}
				<TurnDebug debug={t.debug} full={last} />
			{:else}
				<p class="text-sm text-muted-fg">
					Not kept: Mithrandir keeps what only your most recent turns sent.
				</p>
			{/if}
		</li>
	{/each}
</ol>
