<script lang="ts">
	import Button from '../ui/Button.svelte';
	import Input from '../ui/Input.svelte';

	let {
		title,
		disabled = false,
		onsave
	}: { title: string; disabled?: boolean; onsave: (title: string) => Promise<boolean> } = $props();

	// svelte-ignore state_referenced_locally
	let draft = $state(title);
	const changed = $derived(draft.trim() !== '' && draft.trim() !== title);

	async function submit(event: SubmitEvent) {
		event.preventDefault();
		if (!(await onsave(draft.trim()))) draft = title;
	}
</script>

<form class="flex gap-2" onsubmit={submit}>
	<Input bind:value={draft} aria-label="Title" maxlength={200} {disabled} />
	<Button type="submit" variant="outline" disabled={disabled || !changed}>Rename</Button>
</form>
