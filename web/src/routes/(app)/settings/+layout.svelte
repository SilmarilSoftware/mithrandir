<script lang="ts">
	import { page } from '$app/state';
	import { settingsPages } from '#lib/shell/routes.ts';

	let { data, children } = $props();

	const pages = $derived(settingsPages.filter((p) => !p.admin || data.user.role === 'admin'));
	const isCurrent = (path: string) =>
		page.url.pathname === path || page.url.pathname.startsWith(path + '/');
</script>

<!-- A left menu beside the page on wide screens; a row of pills above it on a phone. -->
<div class="flex flex-col gap-6 md:grid md:grid-cols-[12rem_1fr] md:gap-10">
	<div class="flex min-w-0 flex-col gap-3">
		<h1 class="text-3xl font-bold tracking-tight">Settings</h1>
		<nav aria-label="Settings" class="flex gap-1 overflow-x-auto md:flex-col">
			{#each pages as p (p.path)}
				<!-- Paths come from settingsPages, all under /settings. -->
				<!-- eslint-disable svelte/no-navigation-without-resolve -->
				<a
					href={p.path}
					aria-current={isCurrent(p.path) ? 'page' : undefined}
					class="shrink-0 rounded-full px-3 py-2 text-sm text-muted-fg hover:bg-raised hover:text-fg aria-[current=page]:bg-raised aria-[current=page]:font-semibold aria-[current=page]:text-fg md:rounded-md"
				>
					{p.label}
				</a>
				<!-- eslint-enable svelte/no-navigation-without-resolve -->
			{/each}
		</nav>
	</div>
	<div class="min-w-0">{@render children()}</div>
</div>
