<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import { toast } from '../ui/toast.svelte';
	import Card from '../ui/Card.svelte';
	import Field from '../ui/Field.svelte';
	import Dropdown from '../ui/Dropdown.svelte';

	// How many possible collections one auto-categorize run checks, strongest
	// first, and so the most it suggests. 25 until an admin picks another.
	let { batchSize }: { batchSize: number } = $props();

	const choices = [5, 10, 15, 25, 50, 100];

	// svelte-ignore state_referenced_locally
	let saved = $state(batchSize);
	// svelte-ignore state_referenced_locally
	let picked = $state(String(batchSize));
	let busy = $state(false);
	// A stored size the API took that is not one of the choices still shows.
	const options = $derived(
		choices.includes(saved) ? choices : [...choices, saved].sort((a, b) => a - b)
	);

	async function change() {
		busy = true;
		const { data, error } = await api.PUT('/api/v1/admin/categorize-settings', {
			body: { batchSize: Number(picked) }
		});
		busy = false;
		if (data) saved = data.batchSize;
		else toast(problemDetail(error, 'Could not change the setting.'), 'danger');
		picked = String(saved);
	}
</script>

<Card
	title="Collections per run"
	description="The most collections one auto-categorize run suggests, strongest first. The next run picks up where it stopped. Fewer keeps Review short and runs quick; each suggestion is its own small request to the model, so a higher number makes a run longer, never too big for a small model."
>
	<Field label="Suggest at most">
		<Dropdown
			label="Suggest at most"
			value={picked}
			options={options.map((n) => ({ value: String(n), label: `${n} collections` }))}
			onpick={(v) => ((picked = v), change())}
			disabled={busy}
		/>
	</Field>
</Card>
