<script lang="ts">
	import { api } from '$lib/api/client';

	let version = $state('');
	let failed = $state(false);

	$effect(() => {
		api.GET('/api/v1/version').then(({ data }) => {
			if (data) version = data.version;
			else failed = true;
		});
	});
</script>

<main class="flex min-h-screen flex-col items-center justify-center gap-2 p-4">
	<h1 class="text-4xl font-semibold tracking-tight">Mithrandir</h1>
	<p class="text-sm text-neutral-500" data-testid="server-version">
		{#if version}
			Server {version}
		{:else if failed}
			Server version unavailable
		{:else}
			Connecting…
		{/if}
	</p>
</main>
