<script lang="ts">
	import { resolve } from '$app/paths';

	let {
		name,
		onsignout
	}: {
		/** The signed-in person's name. */
		name: string;
		onsignout: () => void;
	} = $props();

	let open = $state(false);
	let root: HTMLDivElement;

	function outside(event: MouseEvent) {
		if (open && !root.contains(event.target as Node)) open = false;
	}
	function escape(event: KeyboardEvent) {
		if (open && event.key === 'Escape') open = false;
	}
</script>

<svelte:window onclick={outside} onkeydown={escape} />

<div class="relative" bind:this={root}>
	<button
		type="button"
		aria-label="Account"
		aria-expanded={open}
		aria-controls="account-menu"
		class="flex h-9 items-center gap-2 rounded-full border bg-surface pr-1 pl-1 text-sm hover:bg-raised md:pr-3"
		onclick={() => (open = !open)}
	>
		<span
			aria-hidden="true"
			class="flex size-7 items-center justify-center rounded-full bg-raised font-semibold uppercase"
		>
			{name.slice(0, 1)}
		</span>
		<span class="hidden max-w-32 truncate font-medium md:inline" data-testid="signed-in-user">
			{name}
		</span>
	</button>
	{#if open}
		<div
			id="account-menu"
			class="absolute right-0 z-40 mt-2 flex w-56 flex-col gap-1 rounded-lg border bg-surface p-2 shadow-lg"
		>
			<p class="truncate px-3 py-2 text-sm text-muted-fg">Signed in as {name}</p>
			<a
				href={resolve('/settings')}
				class="rounded-md px-3 py-2 text-sm hover:bg-raised"
				onclick={() => (open = false)}
			>
				Settings
			</a>
			<button
				type="button"
				class="rounded-md px-3 py-2 text-left text-sm hover:bg-raised"
				onclick={() => {
					open = false;
					onsignout();
				}}
			>
				Sign out
			</button>
		</div>
	{/if}
</div>
