<script lang="ts">
	import { resolve } from '$app/paths';
	import ChatWorkspace from '$lib/components/chat/ChatWorkspace.svelte';
	import BackLink from '$lib/components/shell/BackLink.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';

	let { data } = $props();
</script>

<BackLink href={resolve(`/libraries/${data.id}`)} label={data.title} />
<PageHeader title={`Chat: ${data.title}`} />
{#key data.id}
	<ChatWorkspace libraryId={data.id} />
{/key}
