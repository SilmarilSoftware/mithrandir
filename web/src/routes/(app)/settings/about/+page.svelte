<script lang="ts">
	import ServerVersion from '$lib/components/ServerVersion.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';
	import Card from '$lib/components/ui/Card.svelte';

	// Plain-text files the server embeds; they open in a new tab.
	const licences = [
		{ file: 'LICENSE', label: 'Apache License 2.0' },
		{ file: 'NOTICE', label: 'Notice' },
		{ file: 'THIRD_PARTY_NOTICES', label: 'Third-party licences' }
	];
</script>

<PageHeader
	title="About"
	description="Mithrandir is a self-hosted assistant for your Plex libraries."
/>
<ServerVersion />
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
