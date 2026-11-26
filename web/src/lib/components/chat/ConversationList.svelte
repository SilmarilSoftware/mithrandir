<script lang="ts">
	import type { components } from '$lib/api/schema';
	import Button from '../ui/Button.svelte';

	type Conversation = components['schemas']['ConversationSummary'];

	let {
		conversations,
		current,
		onopen,
		onnew,
		ondelete
	}: {
		conversations: Conversation[];
		current: string;
		onopen: (id: string) => void;
		onnew: () => void;
		ondelete: (c: Conversation) => void;
	} = $props();
</script>

<nav aria-label="Conversations" class="flex flex-col gap-2">
	<Button variant="outline" onclick={onnew}>New conversation</Button>
	<ul class="flex flex-col gap-1">
		{#each conversations as c (c.id)}
			<li class="group flex items-center gap-1 rounded-md hover:bg-muted">
				<button
					type="button"
					class="min-w-0 flex-1 truncate px-3 py-2 text-left text-sm aria-[current=true]:font-semibold"
					aria-current={c.id === current}
					onclick={() => onopen(c.id)}
				>
					{c.title || 'New conversation'}
				</button>
				<Button
					variant="ghost"
					size="sm"
					aria-label={`Delete ${c.title || 'New conversation'}`}
					onclick={() => ondelete(c)}
				>
					Delete
				</Button>
			</li>
		{/each}
	</ul>
</nav>
