<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import { nouns } from '#lib/library/nouns.ts';
	import type { OutputDetail } from '#lib/outputs/drift.ts';
	import RelativeTime from '../poster/RelativeTime.svelte';
	import Switch from '../ui/Switch.svelte';

	// A managed collection's auto-apply rule: when it is on, new films that
	// fit are added to the collection without a proposal. Turning it on is
	// the person's explicit go-ahead, and they can turn it off at any time.
	let {
		output,
		onsaved,
		now = () => new Date()
	}: {
		output: OutputDetail;
		onsaved: () => Promise<void> | void;
		now?: () => Date;
	} = $props();

	const why: Record<string, string> = {
		drifted: 'someone changed this collection in Plex',
		missing: 'the last sync did not find this collection in Plex',
		lost_access: 'Plex no longer reports you as the server owner',
		deleted: 'the collection was deleted'
	};

	let saving = $state(false);
	let failure = $state('');
	// The switch follows the output. A saved change shows at once and holds
	// until the output reloads, which then wins again (the rule may have
	// turned itself off since).
	let on = $derived(output.autoApply);
	const words = $derived(nouns(output.mediaType));

	async function change(enabled: boolean) {
		saving = true;
		failure = '';
		const { data, error } = await api.PUT('/api/v1/libraries/{id}/outputs/{outputId}/auto-apply', {
			params: { path: { id: output.libraryId, outputId: output.id } },
			body: { enabled }
		});
		saving = false;
		if (!data) {
			failure = problemDetail(error, 'Could not change the rule.');
			return;
		}
		on = data.autoApply;
		await onsaved();
	}
</script>

<section aria-label="Auto-apply" class="flex max-w-xl flex-col gap-1 rounded-md border p-3">
	<div class="flex items-center gap-3">
		<p class="min-w-0 flex-1 text-sm font-medium">Add new {words.many} that fit</p>
		<Switch
			checked={on}
			label={`Add new ${words.many} that fit automatically`}
			disabled={saving}
			onchange={change}
		/>
	</div>
	<p class="text-xs text-muted-fg">
		When a new {words.one} in this library fits “{output.title}”, Mithrandir adds it here without
		asking. Every addition can be undone, and you can turn this off at any time.
	</p>
	{#if on && output.autoApplySetAt}
		<p class="text-xs text-muted-fg">
			Turned on <RelativeTime at={output.autoApplySetAt} {now} />.
		</p>
	{:else if !on && output.autoApplyOff}
		<p role="status" class="text-xs text-danger">
			Turned off <RelativeTime at={output.autoApplyOff.at} {now} /> because {why[
				output.autoApplyOff.reason
			]}.
		</p>
	{/if}
	{#if failure}
		<p role="alert" class="text-sm text-danger">{failure}</p>
	{/if}
</section>
