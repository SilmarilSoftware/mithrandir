<script lang="ts">
	import { onDestroy } from 'svelte';
	import { ApplyTracker } from '$lib/proposals/apply.svelte';
	import { ProposalEditor } from '$lib/proposals/editor.svelte';
	import { moves, type ProposalDetail } from '$lib/proposals/states';
	import PageHeader from '../shell/PageHeader.svelte';
	import Button from '../ui/Button.svelte';
	import Card from '../ui/Card.svelte';
	import ApplyPanel from './ApplyPanel.svelte';
	import ItemGrid from './ItemGrid.svelte';
	import ItemSearch from './ItemSearch.svelte';
	import StateBadge from './StateBadge.svelte';
	import TitleForm from './TitleForm.svelte';

	let { proposal }: { proposal: ProposalDetail } = $props();

	// svelte-ignore state_referenced_locally
	const editor = new ProposalEditor(proposal);
	const apply = new ApplyTracker(editor);
	onDestroy(() => apply.close());
	const p = $derived(editor.proposal);
	const busy = $derived(editor.busy || apply.active);
	const ids = $derived(editor.items.map((i) => i.id));
</script>

<PageHeader title={p.title} description={p.explanation}>
	{#snippet actions()}
		{#each moves(p.state) as move (move.to)}
			<Button
				variant={move.to === 'approved' ? 'primary' : 'outline'}
				disabled={busy}
				onclick={() => editor.setState(move.to)}
			>
				{move.label}
			</Button>
		{/each}
	{/snippet}
</PageHeader>

<div class="flex flex-col gap-6">
	<div class="flex flex-wrap items-center gap-2 text-sm text-muted-fg">
		<StateBadge state={p.state} />
		<span>{p.itemCount} items · {p.type} · {p.target}</span>
	</div>

	<ApplyPanel proposal={p} {apply} disabled={busy} />

	{#if p.editable}
		<Card title="Edit">
			{#key p.title}
				<TitleForm title={p.title} disabled={busy} onsave={(t) => editor.rename(t)} />
			{/key}
			<ItemSearch
				libraryId={p.libraryId}
				exclude={ids}
				disabled={busy}
				onadd={(item) => void editor.add(item)}
			/>
		</Card>
	{:else}
		<p class="text-sm text-muted-fg">This proposal can no longer be edited.</p>
	{/if}

	<ItemGrid
		items={editor.items}
		editable={p.editable}
		disabled={busy}
		onremove={(id) => void editor.remove(id)}
	/>
</div>
