<script lang="ts" generics="L extends { id: string; title: string; serverName?: string }">
	import { byServer, libraryNames, manyServers } from '#lib/library/names.ts';
	import { cn } from '#lib/utils.ts';

	// The library a question is about, inside an ask box or the chat composer,
	// or a filter of libraries: a dropdown when there is a choice, the
	// library's name when there is one. With libraries from two or more
	// servers the open list groups them under each server and the closed one
	// names the server too ("Movies · JVision"). A plain <select> shows the
	// picked option's own text when closed, so the name is drawn over an
	// invisible one that still does the picking.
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
		/** Classes for the visible box, merged over the pill's. */
		class?: string;
	} = $props();

	const detailId = $props.id();
	const names = $derived(libraryNames(libraries));
	const groups = $derived(manyServers(libraries) ? byServer(libraries) : []);
	const title = $derived(names.get(value) ?? (all || names.get(libraries[0]?.id ?? '') || ''));
	const shown = $derived(detail ? `${title} · ${detail}` : title);

	const pill = $derived(
		cn(
			'inline-flex h-11 max-w-48 min-w-0 shrink items-center gap-1.5 rounded-xl bg-raised px-3 text-sm font-medium',
			className
		)
	);
</script>

{#if libraries.length > 1}
	<span class={cn('relative focus-within:outline-2 focus-within:outline-ring', pill)}>
		<span aria-hidden="true" class="truncate">{shown}</span>
		{#if detail}<span class="sr-only" id={detailId}>{detail}</span>{/if}
		<svg
			aria-hidden="true"
			class="ml-auto size-3.5 shrink-0 text-muted-fg"
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="2.2"
			stroke-linecap="round"
			stroke-linejoin="round"
		>
			<path d="m6 9 6 6 6-6" />
		</svg>
		<select
			aria-label={label}
			aria-describedby={detail ? detailId : undefined}
			class="absolute inset-0 size-full cursor-pointer opacity-0"
			{value}
			onchange={(e) => onpick(e.currentTarget.value)}
		>
			{#if all}<option value="">{all}</option>{/if}
			{#if groups.length}
				{#each groups as g (g.server)}
					<optgroup label={g.server}>
						{#each g.libraries as l (l.id)}
							<option value={l.id}>{l.title}</option>
						{/each}
					</optgroup>
				{/each}
			{:else}
				{#each libraries as l (l.id)}
					<option value={l.id}>{l.title}</option>
				{/each}
			{/if}
		</select>
	</span>
{:else if libraries.length}
	<span class={pill}><span class="truncate">{shown}</span></span>
{/if}
