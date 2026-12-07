<script lang="ts">
	// Option C: one line per library, everything in it ticked; "Choose" opens
	// its collections as chips that toggle.
	import Check from './Check.svelte';
	import Chevron from './Chevron.svelte';
	import ServerHeading from './ServerHeading.svelte';
	import { thingsShort } from './data';
	import type { Picks } from './state.svelte';

	let { p }: { p: Picks } = $props();
</script>

<div class="flex flex-col gap-4">
	{#each p.servers as server (server.name)}
		<div class="flex flex-col gap-1">
			{#if p.many}<div class="pb-1"><ServerHeading {server} /></div>{/if}
			<ul class="flex flex-col gap-2">
				{#each server.groups as g (g.id)}
					{@const n = p.count(g)}
					<li class={['rounded-lg', p.isOpen(g) && 'bg-muted/40 ring-1 ring-border']}>
						<div class="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
							<label class="flex min-w-0 flex-1 cursor-pointer items-center gap-3">
								<Check
									on={n === g.rows.length}
									some={n > 0 && n < g.rows.length}
									label="Adopt everything in {g.library}"
									onchange={(on) => p.setGroup(g, on)}
								/>
								<span class="flex min-w-0 flex-col">
									<span class="text-sm font-medium">{g.library}</span>
									<span class="text-xs text-muted-fg">
										{n === g.rows.length ? 'All' : n === 0 ? 'None' : `${n} of ${g.rows.length}`} selected
										· {thingsShort(g.rows)}
									</span>
								</span>
							</label>
							<button
								type="button"
								aria-expanded={p.isOpen(g)}
								onclick={() => p.toggle(g)}
								class="flex items-center gap-1 rounded-full px-2.5 py-1 text-sm text-muted-fg hover:bg-muted hover:text-fg"
							>
								{p.isOpen(g) ? 'Done' : 'Choose'}
								<Chevron open={p.isOpen(g)} />
							</button>
						</div>
						{#if p.isOpen(g)}
							<div class="flex flex-wrap gap-1.5 px-3 pt-1 pb-3">
								{#each g.rows as r (r.id)}
									{@const on = p.on(r)}
									<button
										type="button"
										aria-pressed={on}
										onclick={() => p.set(r, !on)}
										class={[
											'flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-sm',
											on
												? 'border-primary/60 bg-surface text-fg'
												: 'border-dashed text-muted-fg line-through decoration-muted-fg/60'
										]}
									>
										{#if on}
											<svg viewBox="0 0 16 16" class="size-3.5 text-primary" fill="none" stroke="currentColor" stroke-width="2.25" aria-hidden="true">
												<path d="M3 8.5 6.5 12 13 4.5" stroke-linecap="round" stroke-linejoin="round" />
											</svg>
										{/if}
										{r.title}
										<span class="text-xs text-muted-fg tabular-nums">
											{r.kind === 'playlist' ? `Playlist · ${r.itemCount}` : r.itemCount}
										</span>
									</button>
								{/each}
							</div>
						{/if}
					</li>
				{/each}
			</ul>
		</div>
	{/each}
</div>
