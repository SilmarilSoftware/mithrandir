<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '$lib/api/schema';
	import { relativeTime } from '$lib/time';
	import { librarySize } from '../chat/conversations';
	import EmptyState from '../shell/EmptyState.svelte';

	type Library = components['schemas']['Library'];

	// The Library tab's list: one row per library, each a link to its page.
	let { libraries, now = () => new Date() }: { libraries: Library[]; now?: () => Date } = $props();

	const meta = (l: Library) =>
		[
			librarySize(l),
			l.serverName,
			l.syncedAt ? `synced ${relativeTime(l.syncedAt, now())}` : 'not synced yet'
		]
			.filter(Boolean)
			.join(' · ');
</script>

{#if libraries.length === 0}
	<EmptyState title="No libraries yet">
		<a href={resolve('/settings/servers')} class="underline">Connect a Plex server</a> and sync a library
		first.
	</EmptyState>
{:else}
	<ul aria-label="Libraries" class="flex flex-col gap-1">
		{#each libraries as l (l.id)}
			<li>
				<a
					href={resolve(`/libraries/${l.id}`)}
					aria-label={l.title}
					aria-describedby={`library-${l.id}`}
					class="flex flex-col gap-0.5 rounded-md border bg-surface p-3 hover:bg-raised"
				>
					<span class="truncate font-medium">{l.title}</span>
					<span id={`library-${l.id}`} class="text-sm text-muted-fg">{meta(l)}</span>
				</a>
			</li>
		{/each}
	</ul>
{/if}
