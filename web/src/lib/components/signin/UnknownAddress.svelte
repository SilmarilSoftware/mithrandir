<script lang="ts">
	import { onMount } from 'svelte';
	import { api } from '#lib/api/client.ts';

	// Sign-in works only at the instance's addresses. The server checks this
	// page's own origin, which a proxy that rewrites Host does not change.
	let { origin = location.origin }: { origin?: string } = $props();

	let unknown = $state(false);

	onMount(async () => {
		const { data } = await api.GET('/api/v1/auth/address', { params: { query: { origin } } });
		unknown = data?.addressKnown === false;
	});
</script>

{#if unknown}
	<p role="alert" class="mb-4 rounded-md bg-danger-soft px-4 py-3 text-sm text-danger">
		This address isn't set up for Mithrandir. Ask an admin to add it in Settings &gt; Network.
	</p>
{/if}
