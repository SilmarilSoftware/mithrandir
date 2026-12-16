<script lang="ts">
	import type { Snippet } from 'svelte';
	import { resolve } from '$app/paths';
	import Wizard from './Wizard.svelte';

	type Link = {
		href: string;
		label: string;
		/** A count shown on the link, such as proposals waiting; hidden at 0. */
		badge?: number;
		/** The path the link stands for, when its href is one page under it. */
		match?: string;
		/** Other paths the link stays current under, such as pages it leads to. */
		also?: string[];
		/** Shown in the top bar only, not in the phone tab bar. */
		desktopOnly?: boolean;
	};

	let {
		nav,
		current,
		loading = false,
		actions,
		notice,
		children
	}: {
		/** The main places, already resolved: a top bar on desktop, tabs on phones. */
		nav: Link[];
		/** The current path; the link it starts with is marked as the current page. */
		current: string;
		/**
		 * Whether the next page is loading, such as Collections reading every
		 * collection: a bar slides along the bottom of the top bar meanwhile.
		 */
		loading?: boolean;
		/** The account menu, at the end of the top bar. */
		actions?: Snippet;
		/** A line above the top bar that scrolls away, such as the public demo's. */
		notice?: Snippet;
		children: Snippet;
	} = $props();

	// A link with a count says what the count is, for screen readers.
	const name = (link: Link) => (link.badge ? `${link.label}, ${link.badge} waiting` : undefined);

	const under = (path: string) =>
		current === path || (path !== '/' && current.startsWith(path + '/'));

	function isCurrent(link: Link): boolean {
		return [link.match ?? link.href, ...(link.also ?? [])].some(under);
	}

	const tabs = $derived(nav.filter((link) => !link.desktopOnly));
</script>

{#snippet badge(count: number | undefined, tab: boolean)}
	{#if count}
		<span
			class={[
				'rounded-full bg-accent px-1.5 text-xs leading-5 font-semibold text-accent-fg',
				tab && 'absolute top-1 left-1/2 ml-3'
			]}
		>
			{count > 99 ? '99+' : count}
		</span>
	{/if}
{/snippet}

<div class="flex min-h-screen flex-col">
	{@render notice?.()}
	<header class="sticky top-0 z-30 border-b bg-bg/95 backdrop-blur">
		<div class="mx-auto flex h-14 w-full max-w-6xl items-center gap-2 px-4 md:gap-6 md:px-6">
			<a
				href={resolve('')}
				class="flex shrink-0 items-center gap-1.5 font-display text-lg font-semibold tracking-tight lowercase"
			>
				<Wizard class="w-8.5 text-accent" />
				Mithrandir
			</a>
			<nav aria-label="Main" class="hidden items-center gap-1 md:flex">
				{#each nav as link (link.label)}
					<!-- Callers pass hrefs already built with resolve(). -->
					<!-- eslint-disable svelte/no-navigation-without-resolve -->
					<a
						href={link.href}
						aria-current={isCurrent(link) ? 'page' : undefined}
						aria-label={name(link)}
						class="flex items-center gap-2 rounded-full px-3 py-1.5 text-sm text-muted-fg hover:bg-raised hover:text-fg aria-[current=page]:bg-raised aria-[current=page]:font-medium aria-[current=page]:text-fg"
					>
						{link.label}{@render badge(link.badge, false)}
					</a>
					<!-- eslint-enable svelte/no-navigation-without-resolve -->
				{/each}
			</nav>
			<div class="ml-auto flex min-w-0 items-center gap-2">
				{@render actions?.()}
			</div>
		</div>
		{#if loading}
			<!-- Quick pages never show it: it fades in after a moment. -->
			<div
				role="progressbar"
				aria-label="Loading the page"
				class="absolute inset-x-0 -bottom-px h-1 animate-appear overflow-hidden bg-primary/15"
			>
				<div
					class="h-full w-2/5 animate-indeterminate rounded-full bg-primary motion-reduce:w-full motion-reduce:animate-none"
				></div>
			</div>
		{/if}
	</header>
	<main class="mx-auto w-full max-w-6xl flex-1 px-4 pt-6 pb-24 md:px-6 md:pb-10">
		{@render children()}
	</main>
	<nav
		aria-label="Tabs"
		class="fixed inset-x-0 bottom-0 z-30 grid grid-cols-4 border-t bg-surface pb-[env(safe-area-inset-bottom)] md:hidden"
	>
		{#each tabs as link (link.label)}
			<!-- eslint-disable svelte/no-navigation-without-resolve -->
			<a
				href={link.href}
				aria-current={isCurrent(link) ? 'page' : undefined}
				aria-label={name(link)}
				class="relative flex h-14 items-center justify-center text-sm text-muted-fg aria-[current=page]:font-semibold aria-[current=page]:text-accent"
			>
				{link.label}{@render badge(link.badge, true)}
			</a>
			<!-- eslint-enable svelte/no-navigation-without-resolve -->
		{/each}
	</nav>
</div>
