<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';
	import { relativeTime } from '#lib/time.ts';
	import { librarySize } from '../chat/conversations';
	import EmptyState from '../shell/EmptyState.svelte';

	type Library = components['schemas']['Library'];

	// The Collections tab's Browse films section: one card per library, each a
	// link to its films.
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
		<a href={resolve('settings/servers')} class="underline">Connect a Plex server</a> and sync a library
		first.
	</EmptyState>
{:else}
	<ul aria-label="Libraries" class="grid gap-3 sm:grid-cols-[repeat(auto-fill,minmax(18rem,1fr))]">
		{#each libraries as l (l.id)}
			<li class="flex min-w-0 flex-col *:flex-1">
				<a
					href={resolve(`libraries/${l.id}`)}
					aria-label={l.title}
					aria-describedby={`library-${l.id}`}
					class="flex items-center gap-3 rounded-lg border bg-surface px-4 py-3.5 hover:bg-raised"
				>
					<span class="flex min-w-0 flex-1 flex-col gap-0.5">
						<span class="truncate font-semibold">{l.title}</span>
						<span id={`library-${l.id}`} class="text-sm text-muted-fg">{meta(l)}</span>
					</span>
					<svg
						aria-hidden="true"
						class="size-4 shrink-0 text-muted-fg"
						viewBox="0 0 24 24"
						fill="none"
						stroke="currentColor"
						stroke-width="2"
						stroke-linecap="round"
						stroke-linejoin="round"
					>
						<path d="M5 12h14M13 6l6 6-6 6" />
					</svg>
				</a>
			</li>
		{/each}
	</ul>
{/if}
