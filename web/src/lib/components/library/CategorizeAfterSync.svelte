<script lang="ts">
	import { api, problemDetail } from '#lib/api/client.ts';
	import { toast } from '../ui/toast.svelte';
	import Card from '../ui/Card.svelte';
	import Switch from '../ui/Switch.svelte';

	// The instance setting that lets each sync look for new collections on
	// its own. Off by default: nothing categorizes until a person asks.
	let { afterSync }: { afterSync: boolean } = $props();

	// svelte-ignore state_referenced_locally
	let on = $state(afterSync);
	let busy = $state(false);

	async function change(next: boolean) {
		busy = true;
		const { data, error } = await api.PUT('/api/v1/admin/categorize-settings', {
			body: { afterSync: next }
		});
		busy = false;
		if (data) on = data.afterSync;
		else toast(problemDetail(error, 'Could not change the setting.'), 'danger');
	}
</script>

<Card
	title="Look for new collections after each sync"
	description="When this is on, every sync auto-categorizes each library that is on and stages what it finds for review. When it is off, run Auto-categorize from a library's card on Home."
>
	<div class="flex items-center justify-between gap-4 text-sm">
		<span>{on ? 'On' : 'Off'}</span>
		<Switch
			label="Look for new collections after each sync"
			checked={on}
			disabled={busy}
			onchange={change}
		/>
	</div>
</Card>
