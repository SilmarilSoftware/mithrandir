<script lang="ts">
	import ServerVersion from '$lib/components/ServerVersion.svelte';

	let { children } = $props();
</script>

<main class="flex min-h-screen flex-col items-center justify-center gap-6 p-4">
	<h1 class="text-4xl font-semibold tracking-tight">Mithrandir</h1>
	<div class="w-full max-w-md rounded-lg border bg-surface p-6 shadow-sm">
		{@render children()}
	</div>
	<ServerVersion />
</main>
