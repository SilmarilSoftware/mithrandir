<script lang="ts">
	import { resolve } from '$app/paths';
	import { films, kindLabel, type OutputSummary } from '$lib/outputs/drift';
	import { relativeTime } from '$lib/time';
	import PosterStack from '../poster/PosterStack.svelte';
	import EmptyState from '../shell/EmptyState.svelte';
	import Badge from '../ui/Badge.svelte';

	// A library's collections and playlists that Mithrandir manages, each row
	// a link to its page.
	let { outputs, now = () => new Date() }: { outputs: OutputSummary[]; now?: () => Date } =
		$props();

	const meta = (o: OutputSummary) =>
		[
			kindLabel[o.kind],
			films(o.itemCount),
			o.lastSyncedAt ? `added ${relativeTime(o.lastSyncedAt, now())}` : ''
		]
			.filter(Boolean)
			.join(' · ');
</script>

{#if outputs.length === 0}
	<EmptyState title="Nothing in Plex yet">
		Collections and playlists you add to Plex from Review appear here.
	</EmptyState>
{:else}
	<ul aria-label="Collections and playlists" class="flex flex-col gap-1">
		{#each outputs as o (o.id)}
			<li aria-label={o.title}>
				<a
					href={resolve(`/libraries/${o.libraryId}/outputs/${o.id}`)}
					aria-label={o.title}
					aria-describedby={o.autoApply ? `output-${o.id} output-${o.id}-auto` : `output-${o.id}`}
					class="flex items-center gap-3 rounded-md p-2.5 hover:bg-raised/60"
				>
					<span aria-hidden="true" class="flex w-16 shrink-0">
						<PosterStack items={o.posters ?? []} total={o.itemCount} max={3} size="sm" />
					</span>
					<span class="flex min-w-0 flex-1 flex-col gap-0.5">
						<span class="flex min-w-0 items-center gap-2">
							<span class="truncate text-sm font-medium">{o.title}</span>
							{#if o.autoApply}
								<span id={`output-${o.id}-auto`} class="sr-only">
									New films that fit are added automatically.
								</span>
								<span
									aria-hidden="true"
									title="New films that fit are added automatically"
									class="shrink-0"
								>
									<Badge tone="accent">Auto</Badge>
								</span>
							{/if}
						</span>
						<span id={`output-${o.id}`} class="text-xs text-muted-fg">
							{meta(o)}
						</span>
					</span>
				</a>
			</li>
		{/each}
	</ul>
{/if}
