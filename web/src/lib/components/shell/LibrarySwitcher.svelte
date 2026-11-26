<script lang="ts">
	import type { components } from '$lib/api/schema';

	type Library = components['schemas']['Library'];

	let {
		libraries,
		value,
		onpick
	}: {
		libraries: Library[];
		/** The selected library's ID. */
		value: string;
		onpick: (id: string) => void;
	} = $props();

	// Names repeat across servers ("Movies" on two of them), so the server
	// joins the name only then.
	const label = (l: Library) =>
		libraries.some((o) => o.id !== l.id && o.title === l.title)
			? `${l.title} · ${l.serverName}`
			: l.title;
</script>

{#if libraries.length}
	<select
		aria-label="Library"
		class="h-9 max-w-40 min-w-0 truncate rounded-full border bg-surface px-3 text-sm font-medium md:max-w-56"
		{value}
		onchange={(e) => onpick(e.currentTarget.value)}
	>
		{#each libraries as l (l.id)}
			<option value={l.id}>{label(l)}</option>
		{/each}
	</select>
{/if}
