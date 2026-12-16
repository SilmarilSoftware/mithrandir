<script lang="ts">
	import { resolve } from '$app/paths';
	import type { components } from '#lib/api/schema.js';
	import { buttonVariants } from '../ui/button';
	import Button from '../ui/Button.svelte';
	import { groupConversations, libraryLabels } from './conversations';

	type Conversation = components['schemas']['ConversationInLibrary'];
	type Library = components['schemas']['Library'];

	let {
		conversations,
		libraries,
		current,
		now = () => new Date(),
		ondelete
	}: {
		/** The user's conversations in every library, newest first. */
		conversations: Conversation[];
		/** Every library of the user, to name each conversation's. */
		libraries: Library[];
		current: string;
		now?: () => Date;
		ondelete: (c: Conversation) => void;
	} = $props();

	const groups = $derived(groupConversations(conversations, now()));
	const name = (c: Conversation) => c.title || 'New chat';
	const labels = $derived(libraryLabels(conversations, libraries));
</script>

<nav aria-label="Conversations" class="flex flex-col gap-4">
	<a href={resolve('chat')} class={buttonVariants({ variant: 'outline' })}>New chat</a>
	{#each groups as g (g.label)}
		<section class="flex flex-col gap-1" aria-labelledby={`conversations-${g.label}`}>
			<h3 id={`conversations-${g.label}`} class="px-3 text-xs font-medium text-muted-fg uppercase">
				{g.label}
			</h3>
			<ul class="flex flex-col gap-1">
				{#each g.conversations as c (c.id)}
					<!-- The link covers the row; the library, if any, sits under the title. -->
					<li
						class="group relative flex items-center gap-1 rounded-xl hover:bg-raised has-[a[aria-current=page]]:bg-raised"
					>
						<div class="flex min-w-0 flex-1 flex-col px-3 py-2">
							<a
								href={resolve(`chat/${c.id}`)}
								aria-current={c.id === current ? 'page' : undefined}
								class="truncate text-sm after:absolute after:inset-0 after:rounded-xl aria-[current=page]:font-semibold"
							>
								{name(c)}
							</a>
							{#if labels.get(c.id)}
								<span class="truncate text-xs text-muted-fg">{labels.get(c.id)}</span>
							{/if}
						</div>
						<!-- A trash can alone: the label names the chat, the title shows on hover,
						     and it turns red under the pointer because it deletes. -->
						<Button
							variant="ghost"
							size="icon"
							class="relative z-10 mr-1 size-8 text-muted-fg hover:bg-danger-soft hover:text-danger"
							aria-label={`Delete ${name(c)}`}
							title="Delete"
							onclick={() => ondelete(c)}
						>
							<svg
								aria-hidden="true"
								viewBox="0 0 24 24"
								class="size-4"
								fill="none"
								stroke="currentColor"
								stroke-width="2"
								stroke-linecap="round"
								stroke-linejoin="round"
							>
								<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v6M14 11v6" />
							</svg>
						</Button>
					</li>
				{/each}
			</ul>
		</section>
	{/each}
</nav>
