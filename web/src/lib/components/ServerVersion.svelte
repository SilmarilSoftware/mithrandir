<script lang="ts">
	import { api } from '#lib/api/client.ts';

	let version = $state('');
	let failed = $state(false);

	api.GET('/api/v1/version').then(({ data }) => {
		if (data) version = data.version;
		else failed = true;
	});
</script>

<p class="text-sm text-muted-fg" data-testid="server-version">
	{#if version}
		Server {version}
	{:else if failed}
		Server version unavailable
	{:else}
		Connecting…
	{/if}
</p>
