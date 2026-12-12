<script lang="ts">
	import ServerVersion from '#lib/components/ServerVersion.svelte';
	import AuthLayout from '#lib/components/shell/AuthLayout.svelte';

	let { children } = $props();
</script>

<AuthLayout>
	{@render children()}
	{#snippet footer()}<ServerVersion />{/snippet}
</AuthLayout>
