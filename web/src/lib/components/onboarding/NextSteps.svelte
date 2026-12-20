<script lang="ts">
	import { resolve } from '$app/paths';

	let { ready, admin, modelsDone }: { ready: boolean; admin: boolean; modelsDone: boolean } =
		$props();

	const links = $derived([
		{
			href: resolve(''),
			title: 'Browse your libraries',
			text: 'Search your synced libraries and see what Mithrandir knows about each movie and show.'
		},
		{
			href: resolve('review'),
			title: 'Review collection ideas',
			text: 'Suggested collections wait here. Nothing reaches Plex until you approve it.'
		},
		...(admin
			? [
					{
						href: resolve('settings/people'),
						title: 'Invite the people you share Plex with',
						text: 'They sign in with Plex and build playlists of their own.'
					}
				]
			: [])
	]);
</script>

<section aria-label="What's next" class="flex flex-col gap-3">
	<div>
		<h3 class="text-lg font-semibold">{ready ? "You're all set" : "What's next"}</h3>
		{#if !ready}
			<p class="text-sm text-muted-fg">
				{modelsDone
					? 'Your libraries are in. Mithrandir is still looking through them; you can start browsing now.'
					: "Your libraries are in. Choose a model above when you're ready, so Mithrandir can suggest collections."}
			</p>
		{/if}
	</div>
	<ul class="grid gap-3 sm:grid-cols-2">
		{#each links as link (link.href)}
			<li>
				<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -->
				<a
					href={link.href}
					class="flex h-full flex-col gap-1 rounded-lg border bg-surface p-4 shadow-xs hover:border-ring hover:bg-muted/40"
				>
					<span class="font-medium">{link.title}</span>
					<span class="text-sm text-muted-fg">{link.text}</span>
				</a>
			</li>
		{/each}
	</ul>
</section>
