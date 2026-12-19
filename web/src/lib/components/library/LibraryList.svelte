<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';
	import { byServer } from '#lib/library/names.ts';
	import { relativeTime } from '#lib/time.ts';
	import { librarySize } from '../chat/conversations';
	import EmptyState from '../shell/EmptyState.svelte';

	type Library = components['schemas']['Library'];

	let { libraries, now = () => new Date() }: { libraries: Library[]; now?: () => Date } = $props();

	const groups = $derived(byServer(libraries));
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
	{#each groups as group (group.server)}
		<div>
			<h3 class="sticky top-0 bg-surface px-3 py-2 text-sm wrap-anywhere text-muted-fg">
				{group.server}
			</h3>
			<ul aria-label={groups.length > 1 ? group.server : 'Libraries'}>
				{#each group.libraries as l (l.id)}
					<li>
						<a
							href={resolve(`libraries/${l.id}`)}
							aria-label={l.title}
							aria-describedby={`library-${l.id}`}
							class="flex min-h-11 scroll-mt-12 items-center gap-3 rounded-md px-3 py-2 text-sm hover:bg-raised focus-visible:bg-raised"
						>
							<svg
								aria-hidden="true"
								class="size-5 shrink-0"
								viewBox="0 0 24 24"
								fill="none"
								stroke="currentColor"
								stroke-width="1.8"
								stroke-linecap="round"
								stroke-linejoin="round"
							>
								{#if l.mediaType === 'show'}
									<rect x="2" y="4" width="20" height="14" rx="2" />
									<path d="M8 21h8" />
								{:else}
									<rect x="3" y="3" width="18" height="18" rx="2" />
									<path d="M7 3v18M17 3v18M3 12h18M3 7h4m10 0h4M3 17h4m10 0h4" />
								{/if}
							</svg>
							<span class="min-w-0 flex-1 font-medium wrap-anywhere">{l.title}</span>
							<span class="shrink-0 text-muted-fg">{librarySize(l)}</span>
							<span id={`library-${l.id}`} class="sr-only">{meta(l)}</span>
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
								<path d="m9 6 6 6-6 6" />
							</svg>
						</a>
					</li>
				{/each}
			</ul>
		</div>
	{/each}
{/if}
