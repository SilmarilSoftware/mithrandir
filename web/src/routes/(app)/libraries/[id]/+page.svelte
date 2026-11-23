<script lang="ts">
	import { resolve } from '$app/paths';
	import ItemList from '$lib/components/ItemList.svelte';

	let { data } = $props();
</script>

<section class="mx-auto flex max-w-2xl flex-col gap-4">
	<a href={resolve('/libraries')} class="text-sm text-neutral-600 hover:underline">← Libraries</a>
	<h2 class="text-2xl font-semibold">{data.title}</h2>
	{#if data.failure}
		<p role="alert" class="text-red-700">{data.failure}</p>
	{:else}
		<ItemList libraryId={data.id} q={data.q} page={data.page} />
	{/if}
</section>
