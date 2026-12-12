<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import type { HomeLibrary } from '#lib/home/home.ts';
	import ErrorState from '../shell/ErrorState.svelte';
	import Switch from '../ui/Switch.svelte';

	// The libraries Mithrandir does not organise, folded under Home's library
	// table and grouped by server. An admin turns one on with its switch;
	// a member is told an admin can.
	let {
		groups,
		names,
		admin,
		open = false,
		onchanged
	}: {
		groups: { server: string; libraries: HomeLibrary[] }[];
		names: Map<string, string>;
		admin: boolean;
		/** Whether it starts unfolded, as when no library is on yet. */
		open?: boolean;
		onchanged: () => void;
	} = $props();

	// svelte-ignore state_referenced_locally
	let shown = $state(open);
	let busy = $state('');
	let failure = $state('');
	const count = $derived(groups.reduce((n, g) => n + g.libraries.length, 0));
	const id = $props.id();

	async function turnOn(lib: HomeLibrary) {
		[busy, failure] = [lib.id, ''];
		const { error, response } = await api.PUT('/api/v1/admin/libraries/{id}', {
			params: { path: { id: lib.id } },
			body: { enabled: true }
		});
		busy = '';
		if (!response.ok) failure = problemDetail(error, 'Could not turn the library on.');
		onchanged();
	}
</script>

<div class="flex flex-col gap-3 bg-bg px-4 py-3 md:px-5">
	<button
		type="button"
		aria-expanded={shown}
		aria-controls={id}
		class="flex min-h-9 items-center gap-2 text-left text-sm font-semibold"
		onclick={() => (shown = !shown)}
	>
		<svg
			aria-hidden="true"
			class={['size-4 shrink-0 transition-transform', !shown && '-rotate-90']}
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="2"
			stroke-linecap="round"
			stroke-linejoin="round"
		>
			<path d="m6 9 6 6 6-6" />
		</svg>
		Not organised · {count}
		<span class="font-normal text-muted-fg">
			{admin
				? 'switch one on to sync it and get it ready for chat'
				: 'an admin can turn these on in Settings'}
		</span>
	</button>
	{#if shown}
		<div {id} class="flex flex-col gap-3 pb-1">
			{#each groups as g (g.server)}
				<div class="flex flex-col gap-1.5">
					{#if groups.length > 1}<p class="text-xs text-muted-fg">{g.server}</p>{/if}
					<ul
						aria-label={`Not organised on ${g.server}`}
						class="grid gap-1.5 sm:grid-cols-2 lg:grid-cols-4"
					>
						{#each g.libraries as lib (lib.id)}
							<li
								class="flex h-11 items-center justify-between gap-3 rounded-md border bg-surface pr-2 pl-3"
							>
								<span class="truncate text-sm">{lib.title}</span>
								{#if admin}
									<Switch
										label={`Organise ${names.get(lib.id) ?? lib.title}`}
										checked={false}
										disabled={busy === lib.id}
										onchange={() => turnOn(lib)}
									/>
								{/if}
							</li>
						{/each}
					</ul>
				</div>
			{/each}
			{#if failure}<ErrorState message={failure} />{/if}
		</div>
	{/if}
</div>
