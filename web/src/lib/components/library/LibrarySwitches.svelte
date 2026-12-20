<script lang="ts">
	import type { components } from '#lib/api/schema.js';
	import { countOf } from '#lib/library/nouns.js';
	import { toast } from '../ui/toast.svelte';
	import List from '../ui/List.svelte';
	import ListItem from '../ui/ListItem.svelte';
	import Switch from '../ui/Switch.svelte';

	type Library = components['schemas']['Library'];

	let {
		libraries,
		onchange
	}: {
		libraries: Library[];
		/** Turns a library on or off; resolves to why it failed, or ''. */
		onchange: (id: string, enabled: boolean) => Promise<string>;
	} = $props();

	let busy = $state<string | null>(null);

	async function change(lib: Library, enabled: boolean) {
		busy = lib.id;
		const failure = await onchange(lib.id, enabled);
		busy = null;
		if (failure) toast(failure, 'danger');
	}

	const detail = (lib: Library) =>
		!lib.enabled
			? `${lib.serverName} · off`
			: lib.syncState === 'syncing'
				? `${lib.serverName} · syncing`
				: `${lib.serverName} · ${countOf(lib.itemCount, lib.mediaType)}`;
</script>

<!-- Every library on the connected servers, each with an on/off switch. -->
<List label="Libraries">
	{#each libraries as lib (lib.id)}
		<ListItem label={lib.title}>
			<span class="truncate font-medium">{lib.title}</span>
			<span class="text-sm text-muted-fg">{detail(lib)}</span>
			{#snippet actions()}
				<Switch
					label="Organize {lib.title}"
					checked={lib.enabled}
					disabled={busy === lib.id}
					onchange={(on) => change(lib, on)}
				/>
			{/snippet}
		</ListItem>
	{/each}
</List>
