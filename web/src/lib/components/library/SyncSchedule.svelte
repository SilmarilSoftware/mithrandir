<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import { toast } from '../ui/toast.svelte';
	import Card from '../ui/Card.svelte';
	import Field from '../ui/Field.svelte';
	import Dropdown from '../ui/Dropdown.svelte';

	// How often the schedule syncs each Plex server, in seconds; 0 is off.
	let { intervalSeconds }: { intervalSeconds: number } = $props();

	const hour = 3600;
	const choices = [0, 1, 3, 6, 12, 24].map((h) => h * hour);

	function label(secs: number): string {
		if (secs === 0) return 'Off';
		if (secs === hour) return 'Every hour';
		if (secs % hour === 0) return `Every ${secs / hour} hours`;
		return `Every ${Math.round(secs / 60)} minutes`;
	}

	// svelte-ignore state_referenced_locally
	let saved = $state(intervalSeconds);
	// svelte-ignore state_referenced_locally
	let picked = $state(String(intervalSeconds));
	let busy = $state(false);
	// A stored interval the API took that is not one of the choices still shows.
	const options = $derived(
		choices.includes(saved) ? choices : [...choices, saved].sort((a, b) => a - b)
	);

	async function change() {
		busy = true;
		const { data, error } = await api.PUT('/api/v1/admin/sync-settings', {
			body: { intervalSeconds: Number(picked) }
		});
		busy = false;
		if (data) saved = data.intervalSeconds;
		else toast(problemDetail(error, 'Could not change the sync schedule.'), 'danger');
		picked = String(saved);
	}
</script>

<Card
	title="Sync schedule"
	description="How often Mithrandir syncs each Plex server to find new and removed movies and shows. You can always sync by hand from Home."
>
	<Field label="Sync with Plex">
		<Dropdown
			label="Sync with Plex"
			value={picked}
			options={options.map((secs) => ({ value: String(secs), label: label(secs) }))}
			onpick={(v) => ((picked = v), change())}
			disabled={busy}
		/>
	</Field>
</Card>
