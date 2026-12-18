<script lang="ts">
	import { projectURL } from '#lib/demo.svelte.ts';
	import type { DemoSession } from '#lib/session.svelte.ts';

	// The public demo's line above the top bar: what this is, when it starts
	// afresh, and where to get Mithrandir.
	let { demo, now = () => new Date() }: { demo: DemoSession; now?: () => Date } = $props();

	// svelte-ignore state_referenced_locally
	let at = $state(now());
	$effect(() => {
		const timer = setInterval(() => (at = now()), 30_000);
		return () => clearInterval(timer);
	});
	const minutes = $derived(
		Math.max(1, Math.round((Date.parse(demo.resetsAt) - at.getTime()) / 60_000))
	);
</script>

<aside
	aria-label="Demo"
	class="bg-accent px-4 py-1.5 text-center text-xs text-balance text-accent-fg sm:text-sm"
>
	This demo runs on a pretend Plex server and starts afresh in
	{minutes === 1 ? 'a minute' : `${minutes} minutes`}.
	<!-- eslint-disable svelte/no-navigation-without-resolve -- another site -->
	<a
		href={projectURL}
		class="ml-1 inline-block font-semibold underline underline-offset-2 sm:ml-2"
		rel="noopener"
	>
		Get Mithrandir
	</a>
	<!-- eslint-enable svelte/no-navigation-without-resolve -->
</aside>
