<script lang="ts">
	// Option A: a drawer per library, closed; open, a one-column list with small posters.
	import PosterStack from '$lib/components/poster/PosterStack.svelte';
	import Badge from '$lib/components/ui/Badge.svelte';
	import Check from './Check.svelte';
	import Chevron from './Chevron.svelte';
	import ServerHeading from './ServerHeading.svelte';
	import { plural, thingsShort } from './data';
	import type { Picks } from './state.svelte';

	let { p }: { p: Picks } = $props();
</script>

<div class="flex flex-col gap-5">
	{#each p.servers as server (server.name)}
		<div class="flex flex-col gap-2">
			{#if p.many}<ServerHeading {server} />{/if}
			{#each server.groups as g (g.id)}
				{@const n = p.count(g)}
				<div class="rounded-lg border">
					<div class="flex items-center gap-3 pl-4">
						<Check
							on={n === g.rows.length}
							some={n > 0 && n < g.rows.length}
							label="Adopt everything in {g.library}"
							onchange={(on) => p.setGroup(g, on)}
						/>
						<button
							type="button"
							aria-expanded={p.isOpen(g)}
							onclick={() => p.toggle(g)}
							class="flex min-w-0 flex-1 items-center gap-3 rounded-r-lg py-3 pr-4 text-left hover:bg-muted/40"
						>
							<span class="flex min-w-0 flex-1 flex-col">
								<span class="truncate text-sm font-medium">{g.library}</span>
								<span class="truncate text-xs text-muted-fg">{thingsShort(g.rows)}</span>
							</span>
							<span class="shrink-0 text-xs text-muted-fg">
								{n === g.rows.length ? 'All selected' : n === 0 ? 'None selected' : `${n} of ${g.rows.length}`}
							</span>
							<Chevron open={p.isOpen(g)} />
						</button>
					</div>
					{#if p.isOpen(g)}
						<ul class="divide-y border-t">
							{#each g.rows as r (r.id)}
								<li>
									<label class="flex cursor-pointer items-center gap-3 px-4 py-0.5 hover:bg-muted/40">
										<input
											type="checkbox"
											class="size-4 shrink-0 accent-primary"
											checked={p.on(r)}
											onchange={(e) => p.set(r, e.currentTarget.checked)}
										/>
										<span aria-hidden="true" class="flex w-14 shrink-0">
											<PosterStack items={r.posters} total={r.itemCount} max={3} size="sm" />
										</span>
										<span class="min-w-0 flex-1 truncate text-sm">{r.title}</span>
										{#if r.kind === 'playlist'}<Badge>Playlist</Badge>{/if}
										<span class="w-14 shrink-0 text-right text-xs text-muted-fg tabular-nums">
											{plural(r.itemCount, 'film')}
										</span>
									</label>
								</li>
							{/each}
						</ul>
					{/if}
				</div>
			{/each}
		</div>
	{/each}
</div>
