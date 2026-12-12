<script lang="ts">
	import '../app.css';
	import { followSystemTheme } from '#lib/shell/theme.svelte.ts';

	let { children } = $props();

	// Match system keeps following the system while the app is open.
	$effect(followSystemTheme);
</script>

{@render children()}
