<script lang="ts" generics="L extends { id: string; title: string; serverName?: string }">
	import { byServer, libraryNames, manyServers } from '#lib/library/names.ts';
	import { cn } from '#lib/utils.ts';
	import Dropdown from './Dropdown.svelte';

	// The library a question is about, inside an ask box or the chat composer,
	// or a filter of libraries: a dropdown when there is a choice, the
	// library's name when there is one. With libraries from two or more
	// servers the open list groups them under each server and the closed one
	// names the server too ("Movies · JVision").
	let {
		libraries,
		value,
		label,
		detail = '',
		onpick,
		all = '',
		class: className = ''
	}: {
		libraries: L[];
		/** The picked library's id, or '' for the all option. */
		value: string;
		/** The dropdown's accessible name. */
		label: string;
		/** Optional detail beside the chosen library, such as its film count. */
		detail?: string;
		onpick: (id: string) => void;
		/** An option for every library, with the value ''; none when empty. */
		all?: string;
		/** Classes for the visible box, merged over the trigger's. */
		class?: string;
	} = $props();

	const names = $derived(libraryNames(libraries));
	const title = $derived(names.get(value) ?? (all || names.get(libraries[0]?.id ?? '') || ''));
	const shown = $derived(detail ? `${title} · ${detail}` : title);
	const allOption = $derived(all ? [{ value: '', label: all }] : []);
	const groups = $derived(
		manyServers(libraries)
			? byServer(libraries).map((g) => ({
					heading: g.server,
					options: g.libraries.map((l) => ({ value: l.id, label: l.title }))
				}))
			: []
	);
	const options = $derived(
		groups.length
			? allOption
			: [...allOption, ...libraries.map((l) => ({ value: l.id, label: l.title }))]
	);
</script>

{#if libraries.length > 1}
	<Dropdown
		look={all ? 'field' : 'pill'}
		{value}
		{options}
		{groups}
		{label}
		{shown}
		description={detail}
		{onpick}
		class={className}
	/>
{:else if libraries.length}
	<span
		class={cn(
			'inline-flex h-11 max-w-48 min-w-0 shrink items-center rounded-xl bg-raised px-3 text-sm font-medium',
			className
		)}
	>
		<span class="truncate">{shown}</span>
	</span>
{/if}
