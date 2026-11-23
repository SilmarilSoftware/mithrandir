<script lang="ts">
	import LibraryList from '$lib/components/LibraryList.svelte';

	let { data } = $props();
</script>

<section class="mx-auto flex max-w-2xl flex-col gap-4">
	<h2 class="text-2xl font-semibold">Libraries</h2>
	{#if data.failure}
		<p role="alert" class="text-red-700">{data.failure}</p>
	{:else}
		<LibraryList libraries={data.libraries} syncs={data.syncs} />
	{/if}
</section>
