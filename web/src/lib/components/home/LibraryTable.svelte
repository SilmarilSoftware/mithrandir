<script lang="ts">
	import { serverGroups, type HomeLibrary } from '#lib/home/home.ts';
	import { byServer, libraryNames } from '#lib/library/names.ts';
	import { capitalized, nouns } from '#lib/library/nouns.ts';
	import OffLibraries from './OffLibraries.svelte';
	import ServerRows from './ServerRows.svelte';

	// Home's "Your libraries": one table of the libraries that are on, a group
	// per server, then the ones that are off folded away below it.
	let {
		libs,
		admin,
		now = () => new Date(),
		onchanged
	}: {
		libs: HomeLibrary[];
		admin: boolean;
		now?: () => Date;
		/** Runs after an action queued work, so Home reloads its summary. */
		onchanged: () => void;
	} = $props();

	const groups = $derived(serverGroups(libs));
	const off = $derived(byServer(libs.filter((l) => !l.enabled)));
	const names = $derived(libraryNames(libs));
	// The size column says what the libraries that are on hold: Films or
	// Shows, or Titles when they hold both.
	const types = $derived([...new Set(libs.filter((l) => l.enabled).map((l) => l.mediaType))]);
	const size = $derived(types.length === 1 ? capitalized(nouns(types[0]).many) : 'Titles');
</script>

<div class="flex flex-col overflow-hidden rounded-lg border bg-surface">
	{#if groups.length}
		<div
			aria-hidden="true"
			class="libraries-grid hidden border-b px-5 py-2.5 text-xs text-muted-fg md:grid"
		>
			<span>Library</span><span>{size}</span><span>Ready for chat</span><span>Synced</span>
			<span>Auto-categorized</span><span>Waiting</span><span></span>
		</div>
		{#each groups as group (group.connectionId)}
			<ServerRows {group} {names} {admin} {now} {onchanged} />
		{/each}
	{/if}
	{#if off.length}
		<OffLibraries groups={off} {names} {admin} open={!groups.length} {onchanged} />
	{/if}
</div>

<style>
	/* The columns, shared by the header and every library row. */
	:global(.libraries-grid) {
		grid-template-columns: minmax(0, 2fr) 5rem minmax(0, 1.6fr) 7.5rem 9rem 7rem 7.5rem;
		column-gap: 1rem;
		align-items: center;
	}
	@media (width < 64rem) {
		:global(.libraries-grid) {
			grid-template-columns: minmax(0, 1.4fr) 3.5rem minmax(0, 1fr) 5rem 6rem 5.5rem 6.5rem;
			column-gap: 0.75rem;
		}
	}
</style>
