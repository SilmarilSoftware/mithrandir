<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '$lib/api/schema';
	import { buttonVariants } from '../ui/button';
	import Button from '../ui/Button.svelte';
	import { groupConversations } from './conversations';

	type Conversation = components['schemas']['ConversationInLibrary'];

	let {
		conversations,
		current,
		now = () => new Date(),
		ondelete
	}: {
		/** The user's conversations in every library, newest first. */
		conversations: Conversation[];
		current: string;
		now?: () => Date;
		ondelete: (c: Conversation) => void;
	} = $props();

	const groups = $derived(groupConversations(conversations, now()));
	const name = (c: Conversation) => c.title || 'New chat';
</script>

<nav aria-label="Conversations" class="flex flex-col gap-4">
	<a href={resolve('/chat')} class={buttonVariants({ variant: 'outline' })}>New chat</a>
	{#each groups as g (g.label)}
		<section class="flex flex-col gap-1" aria-labelledby={`conversations-${g.label}`}>
			<h3 id={`conversations-${g.label}`} class="px-3 text-xs font-medium text-muted-fg uppercase">
				{g.label}
			</h3>
			<ul class="flex flex-col gap-1">
				{#each g.conversations as c (c.id)}
					<!-- The link covers the row; the library sits under the title. -->
					<li
						class="group relative flex items-center gap-1 rounded-xl hover:bg-raised has-[a[aria-current=page]]:bg-raised"
					>
						<div class="flex min-w-0 flex-1 flex-col px-3 py-2">
							<a
								href={resolve(`/chat/${c.id}`)}
								aria-current={c.id === current ? 'page' : undefined}
								class="truncate text-sm after:absolute after:inset-0 after:rounded-xl aria-[current=page]:font-semibold"
							>
								{name(c)}
							</a>
							<span class="truncate text-xs text-muted-fg">{c.libraryTitle}</span>
						</div>
						<Button
							variant="ghost"
							size="sm"
							class="relative z-10"
							aria-label={`Delete ${name(c)}`}
							onclick={() => ondelete(c)}
						>
							Delete
						</Button>
					</li>
				{/each}
			</ul>
		</section>
	{/each}
</nav>
