<script lang="ts">
	import type { Snippet } from 'svelte';

	let {
		nav,
		current,
		account,
		footer,
		children
	}: {
		/** Links in the navigation, already resolved. */
		nav: { href: string; label: string }[];
		/** The current path; the link it starts with is marked as the current page. */
		current: string;
		/** The signed-in person and their actions, at the bottom of the navigation. */
		account?: Snippet;
		footer?: Snippet;
		children: Snippet;
	} = $props();

	let menuOpen = $state(false);

	const isCurrent = (href: string) => current === href || current.startsWith(href + '/');
</script>

<div class="min-h-screen md:grid md:grid-cols-[15rem_1fr]">
	<aside
		class="flex flex-col border-b bg-surface md:sticky md:top-0 md:h-screen md:border-r md:border-b-0"
	>
		<div class="flex items-center justify-between px-4 py-3">
			<span class="text-lg font-semibold tracking-tight">Mithrandir</span>
			<button
				type="button"
				class="rounded-md px-2 py-1 text-sm hover:bg-muted md:hidden"
				aria-expanded={menuOpen}
				aria-controls="app-nav"
				onclick={() => (menuOpen = !menuOpen)}
			>
				Menu
			</button>
		</div>
		<div
			id="app-nav"
			class={['flex-1 flex-col gap-4 px-2 pb-3 md:flex', menuOpen ? 'flex' : 'hidden']}
		>
			<nav aria-label="Main" class="flex flex-col gap-0.5">
				{#each nav as item (item.href)}
					<!-- Callers pass hrefs already built with resolve(). -->
					<!-- eslint-disable svelte/no-navigation-without-resolve -->
					<a
						href={item.href}
						aria-current={isCurrent(item.href) ? 'page' : undefined}
						class="rounded-md px-3 py-2 text-sm text-muted-fg hover:bg-muted hover:text-fg aria-[current=page]:bg-accent aria-[current=page]:font-medium aria-[current=page]:text-accent-fg"
						onclick={() => (menuOpen = false)}
					>
						{item.label}
					</a>
					<!-- eslint-enable svelte/no-navigation-without-resolve -->
				{/each}
			</nav>
			{#if account}
				<div class="mt-auto flex flex-col gap-2 border-t px-3 pt-3">{@render account()}</div>
			{/if}
		</div>
	</aside>
	<div class="flex min-w-0 flex-col">
		<main class="mx-auto w-full max-w-5xl flex-1 px-4 py-6 md:px-8">{@render children()}</main>
		{#if footer}<footer class="px-4 py-3 md:px-8">{@render footer()}</footer>{/if}
	</div>
</div>
