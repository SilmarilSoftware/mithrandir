<script lang="ts" generics="L extends { id: string; title: string }">
	// The library a question is about, inside an ask box or the chat composer:
	// a dropdown when there is a choice, the library's name when there is one.
	let {
		libraries,
		value,
		label,
		onpick
	}: {
		libraries: L[];
		/** The picked library's id. */
		value: string;
		/** The dropdown's accessible name. */
		label: string;
		onpick: (id: string) => void;
	} = $props();

	const pill =
		'h-11 max-w-36 min-w-0 shrink truncate rounded-xl bg-raised px-3 text-sm font-medium';
</script>

{#if libraries.length > 1}
	<select aria-label={label} class={pill} {value} onchange={(e) => onpick(e.currentTarget.value)}>
		{#each libraries as l (l.id)}
			<option value={l.id}>{l.title}</option>
		{/each}
	</select>
{:else if libraries.length}
	<span class="{pill} inline-flex items-center">{libraries[0].title}</span>
{/if}
