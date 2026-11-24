<script lang="ts">
	let { href, label }: { href: string; label: string } = $props();
</script>

<!-- Callers pass an href already built with resolve(). -->
<!-- eslint-disable svelte/no-navigation-without-resolve -->
<a {href} class="mb-4 inline-block text-sm text-muted-fg hover:text-fg hover:underline">
	← {label}
</a>
<!-- eslint-enable svelte/no-navigation-without-resolve -->
