<script lang="ts">
	import { api } from '#lib/api/client.ts';
	import type { components } from '#lib/api/schema.js';
	import { costText, lookFooter, lookGroups } from '#lib/onboarding/firstlook.ts';
	import type { SetupFlow } from '#lib/onboarding/flow.svelte.ts';
	import { cn } from '#lib/utils.ts';
	import ErrorState from '../shell/ErrorState.svelte';
	import Button from '../ui/Button.svelte';
	import Progress from '../ui/Progress.svelte';

	let {
		flow,
		blocker = '',
		oncontinue
	}: {
		flow: SetupFlow;
		/** Why the step's button is off, in one line; '' once every library is ready. */
		blocker?: string;
		/** Opens the next step; absent when First look is the last one. */
		oncontinue?: () => void;
	} = $props();

	type Estimate = components['schemas']['CategorizeEstimate'];

	let retryFailure = $state('');
	let categorizeFailure = $state('');
	let starting = $state(false);
	// The libraries ticked for suggestions; all start unticked.
	let ticked = $state<string[]>([]);
	// Each tickable library's run estimate, by ID; null while it loads.
	let estimates = $state<Record<string, Estimate | null | undefined>>({});

	const admin = $derived(flow.models !== null);
	const on = $derived(flow.home.filter((l) => l.enabled));
	const groups = $derived(lookGroups(on, flow.servers, admin));
	// With one server, no server names: they would only repeat themselves.
	const labelled = $derived(flow.servers.filter((s) => s.connectionId !== null).length > 1);
	const tickable = $derived(
		groups.flatMap((g) => g.rows.filter((r) => r.pick === 'tick').map((r) => r.lib.id))
	);
	// A library that ran meanwhile, from Home in another tab say, drops out.
	const picked = $derived(ticked.filter((id) => tickable.includes(id)));
	const footer = $derived(lookFooter(picked.map((id) => estimates[id] ?? undefined)));
	const ready = $derived(blocker === '');
	const syncFailure = $derived(retryFailure || flow.syncFailure);

	// A paid cloud model's run costs money, so each row says how much.
	$effect(() => {
		for (const id of tickable) {
			if (id in estimates) continue;
			estimates[id] = null;
			void api
				.GET('/api/v1/libraries/{id}/categorize', { params: { path: { id } } })
				.then(({ data }) => (estimates[id] = data?.estimate));
		}
	});

	function toggle(id: string, checked: boolean) {
		ticked = checked ? [...ticked, id] : ticked.filter((x) => x !== id);
	}

	async function retrySync() {
		retryFailure = await flow.retrySync();
	}

	// Starts a run for each ticked library, then moves on; a run that will not
	// start says why and keeps the step open.
	async function go() {
		categorizeFailure = '';
		starting = true;
		for (const id of picked) {
			const failure = await flow.categorize(id);
			if (failure) {
				categorizeFailure = failure;
				starting = false;
				return;
			}
			ticked = ticked.filter((x) => x !== id);
		}
		starting = false;
		oncontinue?.();
	}
</script>

<!-- Setup's First look: follows each library's sync and search index; an admin ticks the libraries to get collection suggestions for, and one button starts them and moves on. -->
<p class="text-sm">
	{#if admin && tickable.length}
		Mithrandir reads each library you turned on and indexes it so chat can search by meaning. It can
		also suggest collections: movies or shows that belong together, like a series or a director's
		work. Tick the libraries you want suggestions for.
	{:else}
		Mithrandir reads each library you turned on and indexes it so chat can search by meaning. A big
		library takes a while; you can leave this page and come back.
	{/if}
</p>

{#if syncFailure}
	<ErrorState message={syncFailure} onretry={retrySync} />
{/if}

{#if on.length === 0}
	<p class="text-sm text-muted-fg">
		{admin
			? 'Turn on a library above, and its progress shows here.'
			: 'Your libraries show here once a server is connected.'}
	</p>
{/if}

{#each groups as group (group.server)}
	<section aria-label={labelled ? group.server : 'Libraries'} class="flex flex-col gap-2">
		{#if labelled}
			<h4 class="flex items-center gap-2 text-sm text-muted-fg">
				<svg
					aria-hidden="true"
					viewBox="0 0 24 24"
					class="size-4"
					fill="none"
					stroke="currentColor"
					stroke-width="2"
					stroke-linecap="round"
					stroke-linejoin="round"
				>
					<rect x="3" y="4" width="18" height="7" rx="2" />
					<rect x="3" y="13" width="18" height="7" rx="2" />
					<path d="M7 7.5h.01M7 16.5h.01" />
				</svg>
				<span class="font-semibold text-fg">{group.server}</span>
				<span>{group.note}</span>
			</h4>
		{/if}
		<ul class="flex flex-col gap-2">
			{#each group.rows as row (row.lib.id)}
				{const id = $derived(row.lib.id)}
				{const isPicked = $derived(picked.includes(id))}
				{const cost = $derived(costText(estimates[id] ?? undefined))}
				<li aria-label={row.lib.title}>
					<label
						class={cn(
							'flex min-h-16 items-center gap-3 rounded-md border px-3.5 py-3 transition-colors',
							row.pick === 'tick' && 'cursor-pointer hover:border-accent/60',
							isPicked && 'border-accent bg-accent/10',
							row.pick === 'owner' && 'bg-raised/50'
						)}
					>
						{#if row.pick === 'tick'}
							<input
								type="checkbox"
								class="size-5 shrink-0 accent-accent"
								checked={isPicked}
								disabled={starting}
								aria-label="Suggest collections for {row.lib.title}{labelled
									? ` on ${group.server}`
									: ''}"
								onchange={(e) => toggle(id, e.currentTarget.checked)}
							/>
						{:else if row.pick === 'owner'}
							<svg
								aria-hidden="true"
								viewBox="0 0 24 24"
								class="size-5 shrink-0 text-muted-fg"
								fill="none"
								stroke="currentColor"
								stroke-width="2"
								stroke-linecap="round"
							>
								<rect x="5" y="11" width="14" height="10" rx="2" />
								<path d="M8 11V8a4 4 0 0 1 8 0v3" />
							</svg>
						{/if}
						<span class="flex min-w-0 flex-1 flex-col gap-1">
							<span class="font-medium">{row.lib.title}</span>
							<span
								role="status"
								aria-label="{row.lib.title} status"
								class={cn('text-sm text-muted-fg', row.state === 'failed' && 'text-danger')}
							>
								{row.text}
							</span>
							{#if row.bar}
								<span class="max-w-60">
									<Progress
										label="{row.lib.title} progress"
										value={row.bar.done}
										max={row.bar.total}
									/>
								</span>
							{/if}
						</span>
						{#if row.pick === 'owner'}
							<span class="max-w-44 text-right text-sm text-muted-fg">
								Only {group.server}'s owner can add collections
							</span>
						{:else if row.pick === 'tick' && isPicked && row.state !== 'done'}
							<span class="max-w-44 text-right text-sm text-muted-fg">Starts once it's ready</span>
						{:else if row.pick === 'tick' && cost}
							<span class="max-w-44 text-right text-sm text-muted-fg">{cost}</span>
						{/if}
					</label>
				</li>
			{/each}
		</ul>
	</section>
{/each}

{#if categorizeFailure}
	<ErrorState message={categorizeFailure} />
{/if}

{#if oncontinue || picked.length}
	<div
		class="flex flex-col gap-3 border-t pt-4 sm:flex-row sm:items-center sm:justify-between sm:gap-4"
	>
		{#if !ready}
			<p class="text-sm text-muted-fg">{blocker}</p>
		{:else if admin && tickable.length}
			<p class="flex max-w-md flex-col gap-1 text-sm text-muted-fg">
				<span class="text-fg">{footer.head}</span>
				<span>{footer.note}</span>
			</p>
		{:else}
			<span></span>
		{/if}
		<Button class="shrink-0" disabled={!ready || starting} onclick={go}>
			{picked.length
				? oncontinue
					? 'Suggest collections and continue'
					: 'Suggest collections'
				: 'Continue'}
		</Button>
	</div>
{/if}
