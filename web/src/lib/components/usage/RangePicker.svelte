<script lang="ts">
	import { resolve } from '$app/paths';

	// The periods the usage page shows, as links so each one has its own URL.
	let { days }: { days: number } = $props();

	const base = resolve('settings/usage');
	const ranges = [
		{ days: 7, label: '7 days' },
		{ days: 30, label: '30 days' },
		{ days: 90, label: '90 days' },
		{ days: 365, label: '1 year' }
	];
</script>

<nav aria-label="Period" class="flex gap-1 overflow-x-auto">
	{#each ranges as r (r.days)}
		<!-- base is resolve()d; the rule cannot follow it into the loop. -->
		<!-- eslint-disable svelte/no-navigation-without-resolve -->
		<a
			href={`${base}?days=${r.days}`}
			aria-current={r.days === days ? 'page' : undefined}
			class="shrink-0 rounded-full px-3 py-1.5 text-sm text-muted-fg hover:bg-raised hover:text-fg aria-[current=page]:bg-raised aria-[current=page]:font-semibold aria-[current=page]:text-fg"
		>
			{r.label}
		</a>
		<!-- eslint-enable svelte/no-navigation-without-resolve -->
	{/each}
</nav>
