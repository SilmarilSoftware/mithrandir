<script lang="ts">
	import Button from '$lib/components/ui/Button.svelte';
	import Field from '$lib/components/ui/Field.svelte';
	import Input from '$lib/components/ui/Input.svelte';
	import Select from '$lib/components/ui/Select.svelte';
	import { toast } from '$lib/components/ui/toast.svelte';
	import { roleLabels, type ModelSettings, type Role } from './settings.svelte';

	let { settings, role }: { settings: ModelSettings; role: Role } = $props();

	// svelte-ignore state_referenced_locally
	let providerId = $state(role.providerId ?? '');
	// svelte-ignore state_referenced_locally
	let model = $state(role.model ?? '');
	const label = $derived(roleLabels[role.role]);
	const listId = $derived(`role-models-${role.role}`);

	async function save(event: SubmitEvent) {
		event.preventDefault();
		const failure = await settings.assign(role.role, providerId, model);
		toast(failure || `${label} now uses ${model}.`, failure ? 'danger' : 'success');
	}
</script>

<form aria-label="{label} role" class="flex flex-wrap items-end gap-3" onsubmit={save}>
	<span class="w-24 pb-2 font-medium">{label}</span>
	<div class="min-w-40 flex-1">
		<Field label="Provider">
			<Select bind:value={providerId} required>
				<option value="" disabled>Pick a provider</option>
				{#each settings.providers as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
			</Select>
		</Field>
	</div>
	<div class="min-w-40 flex-1">
		<Field label="Model"><Input bind:value={model} required list={listId} /></Field>
	</div>
	{#if providerId}
		{#await settings.models(providerId) then list}
			<datalist id={listId}>
				{#each list.models ?? [] as m (m)}<option value={m}></option>{/each}
			</datalist>
		{/await}
	{/if}
	<Button type="submit" variant="outline">Save</Button>
</form>
