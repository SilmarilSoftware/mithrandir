<script lang="ts">
	// Mockup page for the onboarding adopt step (not shipped).
	// ?v=a|b|c  &open=movies,anime  &servers=1|2  &unpick=id,id
	import { page } from '$app/state';
	import AppShell from '$lib/components/shell/AppShell.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';
	import SetupStep from '$lib/components/onboarding/SetupStep.svelte';
	import Button from '$lib/components/ui/Button.svelte';
	import Progress from '$lib/components/ui/Progress.svelte';
	import OptionA from './OptionA.svelte';
	import OptionB from './OptionB.svelte';
	import OptionC from './OptionC.svelte';
	import { servers, things } from './data';
	import { Picks } from './state.svelte';

	const q = page.url.searchParams;
	const v = q.get('v') ?? 'a';
	const list = (k: string) => (q.get(k) ?? '').split(',').filter(Boolean);
	const p = new Picks(q.get('servers') === '1' ? servers.slice(0, 1) : servers, list('unpick'), list('open'));

	const nav = [
		{ href: '/', label: 'Home' },
		{ href: '/chat', label: 'Chat' },
		{ href: '/review', label: 'Review' },
		{ href: '/collections', label: 'Collections' },
		{ href: '/settings', label: 'Settings', desktopOnly: true }
	];
	const done = [
		['Connect your Plex server', 'Connected to choicetv and JVision.'],
		['Pick the libraries to organise', 'Organising Anime Movies and Movies.'],
		['Choose an AI model', 'Every job has a model.'],
		['First look', '1,115 movies ready.']
	];
	const all = $derived(p.picked.length === p.rows.length);
</script>

<AppShell {nav} current="/welcome">
	<PageHeader
		title="Welcome, Mike"
		description="A few steps get Mithrandir ready to organise your movies. You can change all of it later."
	/>
	<div class="flex max-w-3xl flex-col gap-6">
		<div class="flex flex-col gap-2">
			<p class="text-sm text-muted-fg">4 of 6 steps done</p>
			<Progress label="Setup progress" value={4} max={6} />
		</div>
		<ol class="flex flex-col gap-3">
			{#each done as [title, summary], i (title)}
				<SetupStep number={i + 1} {title} {summary} done open={false} ontoggle={() => {}}>
					<span></span>
				</SetupStep>
			{/each}
			<div id="adopt" class="contents">
				<SetupStep
					number={5}
					title="Your collections and playlists in Plex"
					done={false}
					optional
					open
					ontoggle={() => {}}
				>
					<p class="text-sm">
						Mithrandir can look after the collections and playlists you already made in Plex,
						alongside its own. Adopting changes nothing in Plex; from then on, a sync puts back
						changes made to them in Plex.
					</p>
					<div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
						<span class="text-muted-fg">
							{p.picked.length} of {p.rows.length} selected
						</span>
						<button
							type="button"
							class="text-sm underline-offset-2 hover:underline disabled:text-muted-fg disabled:no-underline"
							disabled={all}
							onclick={() => (p.unpicked = [])}>Select all</button
						>
						<button
							type="button"
							class="text-sm underline-offset-2 hover:underline disabled:text-muted-fg disabled:no-underline"
							disabled={p.picked.length === 0}
							onclick={() => (p.unpicked = p.rows.map((r) => r.id))}>Select none</button
						>
					</div>
					{#if v === 'a'}<OptionA {p} />{:else if v === 'b'}<OptionB {p} />{:else}<OptionC {p} />{/if}
					<div class="flex flex-wrap items-center gap-3">
						<Button disabled={p.picked.length === 0}>
							{p.picked.length ? `Adopt ${things(p.picked)}` : 'Adopt'}
						</Button>
						<Button variant="outline">Skip</Button>
						<p class="text-sm text-muted-fg">
							You can adopt them later under
							<a href="/collections" class="underline">Collections › Made in Plex</a>.
						</p>
					</div>
				</SetupStep>
			</div>
			<SetupStep number={6} title="Get new films right away" done={false} optional open={false} ontoggle={() => {}}>
				<span></span>
			</SetupStep>
		</ol>
	</div>
</AppShell>
