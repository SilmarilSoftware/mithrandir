<script lang="ts">
	import Addresses from '#lib/components/network/Addresses.svelte';
	import TrustedProxies from '#lib/components/network/TrustedProxies.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import PageHeader from '#lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="Network"
	description="Where Mithrandir is reached. Add an address before you open Mithrandir at a new name, such as a reverse proxy."
/>
{#if data.addresses}
	<Addresses addresses={data.addresses} />
{:else}
	<ErrorState message={data.failure} />
{/if}
<div class="mt-6">
	{#if data.proxies}
		<TrustedProxies proxies={data.proxies} />
	{:else}
		<ErrorState message={data.proxiesFailure} />
	{/if}
</div>
