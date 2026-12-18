<script lang="ts">
	import { cn } from '#lib/utils.ts';

	// Text that reads as plain text and edits in place: Enter or leaving the
	// field saves a change, Escape puts the old text back. A refused save
	// also puts it back.
	let {
		label,
		value,
		onsave,
		required = false,
		multiline = false,
		maxlength,
		placeholder,
		disabled = false,
		class: className
	}: {
		/** The field's accessible name. */
		label: string;
		value: string;
		/** Saves a changed value; false means it was refused. */
		onsave: (value: string) => Promise<boolean>;
		/** Whether an empty value is refused (it then reverts). */
		required?: boolean;
		/** Wrap a description to its content. Enter still saves it. */
		multiline?: boolean;
		maxlength?: number;
		placeholder?: string;
		disabled?: boolean;
		class?: string;
	} = $props();

	// The text being edited; a new value from outside (a save or a reload)
	// replaces it.
	let draft = $derived(value);
	let saving = false;

	async function commit() {
		const next = draft.trim();
		if (saving || next === value || (required && !next)) {
			draft = value;
			return;
		}
		saving = true;
		try {
			if (!(await onsave(next))) draft = value;
		} finally {
			saving = false;
		}
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.isComposing || (multiline && event.shiftKey && event.key === 'Enter')) return;
		const input = event.currentTarget as HTMLInputElement | HTMLTextAreaElement;
		if (event.key === 'Enter') {
			event.preventDefault();
			input.blur();
		} else if (event.key === 'Escape') {
			draft = value;
			// Leaving now finds nothing changed, so nothing saves.
			input.blur();
		}
	}

	const field = $derived({
		'aria-label': label,
		maxlength,
		placeholder,
		disabled,
		required,
		onblur: commit,
		onkeydown,
		class: cn(
			'-ml-2.5 w-full min-w-0 rounded-md border border-transparent bg-transparent px-2.5 py-1 placeholder:text-muted-fg hover:border-border focus:border-ring focus:bg-surface focus:outline-none disabled:opacity-60',
			multiline && 'field-sizing-content resize-none',
			className
		)
	});
</script>

{#if multiline}
	<textarea {...field} bind:value={draft}></textarea>
{:else}
	<input {...field} bind:value={draft} />
{/if}
