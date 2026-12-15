<script lang="ts">
	import ServerVersion from '#lib/components/ServerVersion.svelte';
	import Wizard from '#lib/components/shell/Wizard.svelte';
	import Card from '#lib/components/ui/Card.svelte';

	// Plain-text files the server embeds; they open in a new tab.
	const licences = [
		{ file: 'LICENSE', label: 'Apache License 2.0' },
		{ file: 'NOTICE', label: 'Notice' },
		{ file: 'THIRD_PARTY_NOTICES', label: 'Third-party licences' }
	];
</script>

<!-- The wizard over the name, like a new chat's welcome. The heading stays
     "About", like every settings page's menu name, for screen readers. -->
<header class="mb-8 flex flex-col items-center gap-2 pt-2 text-center">
	<h2 class="sr-only">About</h2>
	<Wizard class="mb-2 w-17 text-accent sm:w-20" />
	<p class="text-2xl font-semibold tracking-tight sm:text-3xl">Mithrandir</p>
	<p class="text-muted-fg">Your personal AI film curator for Plex.</p>
	<ServerVersion />
</header>
<Card
	title="Licences"
	description="Mithrandir is open source under the Apache License 2.0. It is built on open-source software from many people, whose licences and notices ship with every copy."
>
	<ul class="flex flex-col gap-1 text-sm">
		{#each licences as l (l.file)}
			<li>
				<!-- eslint-disable svelte/no-navigation-without-resolve -- a server file, not an app route -->
				<a
					href={`/api/v1/licences/${l.file}`}
					target="_blank"
					rel="noopener noreferrer"
					class="underline hover:text-fg"
				>
					{l.label}
				</a>
				<!-- eslint-enable svelte/no-navigation-without-resolve -->
			</li>
		{/each}
	</ul>
</Card>
