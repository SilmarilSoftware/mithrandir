<script lang="ts">
	import Home from '$lib/components/home/Home.svelte';
	import ErrorState from '$lib/components/shell/ErrorState.svelte';

	let { data } = $props();
</script>

{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<Home
		libraries={data.libraries}
		autoAdded={data.autoAdded}
		name={data.user.displayName || data.user.username}
		admin={data.user.role === 'admin'}
	/>
{/if}
