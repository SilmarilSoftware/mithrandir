<script lang="ts">
	// Option B: one table like Home's, server bands, library rows that open into
	// a dense two-column list of names with no posters.
	import Check from './Check.svelte';
	import Chevron from './Chevron.svelte';
	import ServerHeading from './ServerHeading.svelte';
	import { thingsShort } from './data';
	import type { Picks } from './state.svelte';

	let { p }: { p: Picks } = $props();
</script>

<div class="overflow-hidden rounded-lg border">
	{#each p.servers as server, si (server.name)}
		{#if p.many}
			<div class={['bg-muted/50 px-4 py-2', si > 0 && 'border-t']}>
				<ServerHeading {server} />
			</div>
		{/if}
		{#each server.groups as g, gi (g.id)}
			{@const n = p.count(g)}
			<div class={[(p.many || si > 0 || gi > 0) && 'border-t']}>
				<div class="flex items-center gap-3 pr-4">
					<button
						type="button"
						aria-expanded={p.isOpen(g)}
						aria-label="Show {g.library}"
						onclick={() => p.toggle(g)}
						class="flex items-center self-stretch pr-1 pl-4 hover:bg-muted/40"
					>
						<Chevron open={p.isOpen(g)} />
					</button>
					<Check
						on={n === g.rows.length}
						some={n > 0 && n < g.rows.length}
						label="Adopt everything in {g.library}"
						onchange={(on) => p.setGroup(g, on)}
					/>
					<button
						type="button"
						onclick={() => p.toggle(g)}
						class="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2 py-2.5 text-left"
					>
						<span class="text-sm font-medium">{g.library}</span>
						<span class="text-xs text-muted-fg">{thingsShort(g.rows)}</span>
					</button>
					<span class="shrink-0 text-xs text-muted-fg tabular-nums">
						{n} of {g.rows.length}
					</span>
				</div>
				{#if p.isOpen(g)}
					<ul class="grid gap-x-6 px-4 pb-3 pl-[3.25rem] sm:grid-cols-2">
						{#each g.rows as r (r.id)}
							<li>
								<label class="flex cursor-pointer items-center gap-2.5 rounded-sm px-1 py-1 hover:bg-muted/40">
									<input
										type="checkbox"
										class="size-4 shrink-0 accent-primary"
										checked={p.on(r)}
										onchange={(e) => p.set(r, e.currentTarget.checked)}
									/>
									<span class="min-w-0 flex-1 truncate text-sm">{r.title}</span>
									{#if r.kind === 'playlist'}
										<span class="text-xs text-muted-fg">Playlist ·</span>
									{/if}
									<span class="shrink-0 text-xs text-muted-fg tabular-nums">{r.itemCount}</span>
								</label>
							</li>
						{/each}
					</ul>
				{/if}
			</div>
		{/each}
	{/each}
</div>
