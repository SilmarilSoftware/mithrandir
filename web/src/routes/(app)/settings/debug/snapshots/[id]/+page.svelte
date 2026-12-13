<script lang="ts">
	import { resolve } from '$app/paths';
	import ChatDebugSnapshot from '#lib/components/chat/ChatDebugSnapshot.svelte';
	import BackLink from '#lib/components/shell/BackLink.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';

	let { data } = $props();
</script>

<BackLink href={resolve('settings/debug')} label="Debug" />
{#if data.snapshot}
	<ChatDebugSnapshot snapshot={data.snapshot} />
{:else}
	<ErrorState message={data.failure} />
{/if}
