<script lang="ts">
	import type { Server } from './data';
	let { server }: { server: Server } = $props();
</script>

<p class="flex flex-wrap items-baseline gap-x-2 text-sm">
	<span class="font-semibold">{server.name}</span>
	<span class="text-muted-fg">
		{server.owned ? 'Your server' : 'Shared with you · only your own playlists'}
	</span>
</p>
