<script lang="ts">
	import ServerList from '$lib/components/ServerList.svelte';

	let { data } = $props();
</script>

<section class="mx-auto flex max-w-2xl flex-col gap-4">
	<h2 class="text-2xl font-semibold">Servers</h2>
	<p class="text-neutral-600">Connect a Plex server to use its libraries in Mithrandir.</p>
	{#if data.failure}
		<p role="alert" class="text-red-700">{data.failure}</p>
	{:else}
		<ServerList servers={data.servers} />
	{/if}
</section>
