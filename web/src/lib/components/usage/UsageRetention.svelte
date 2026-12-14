<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import { toast } from '../ui/toast.svelte';
	import Card from '../ui/Card.svelte';
	import Field from '../ui/Field.svelte';
	import Dropdown from '../ui/Dropdown.svelte';

	type Days = 0 | 90 | 180 | 365 | 730;

	// How many days of usage history the instance keeps; 0 keeps all of it.
	let { retentionDays }: { retentionDays: Days } = $props();

	const choices: { days: Days; label: string }[] = [
		{ days: 90, label: '3 months' },
		{ days: 180, label: '6 months' },
		{ days: 365, label: '1 year' },
		{ days: 730, label: '2 years' },
		{ days: 0, label: 'Keep everything' }
	];

	// svelte-ignore state_referenced_locally
	let saved = $state(retentionDays);
	// svelte-ignore state_referenced_locally
	let picked = $state(String(retentionDays));
	let busy = $state(false);

	async function change() {
		busy = true;
		const { data, error } = await api.PUT('/api/v1/admin/usage-settings', {
			body: { retentionDays: Number(picked) as Days }
		});
		busy = false;
		if (data) saved = data.retentionDays;
		else toast(problemDetail(error, 'Could not change how long usage is kept.'), 'danger');
		picked = String(saved);
	}
</script>

<Card
	title="Usage history"
	description="How long this page keeps model calls, active hours and work with Plex, and how far back everyone's Activity goes. Older history is deleted within the hour."
>
	<Field label="Keep usage for">
		<Dropdown
			label="Keep usage for"
			value={picked}
			options={choices.map((c) => ({ value: String(c.days), label: c.label }))}
			onpick={(v) => ((picked = v), change())}
			disabled={busy}
		/>
	</Field>
</Card>
