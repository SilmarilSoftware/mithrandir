<script lang="ts">
	import Badge from '#lib/components/ui/Badge.svelte';
	import Button from '#lib/components/ui/Button.svelte';
	import ListItem from '#lib/components/ui/ListItem.svelte';
	import RelativeTime from '#lib/components/poster/RelativeTime.svelte';
	import { session } from '#lib/session.svelte.ts';
	import { userName, type User } from './directory.svelte';

	let { user, ondisable, onremove }: { user: User; ondisable: () => void; onremove: () => void } =
		$props();

	// An admin cannot disable or remove themselves; the server refuses it too.
	const self = $derived(session.user?.id === user.id);
</script>

<ListItem label={user.username}>
	<span class="flex flex-wrap items-center gap-2 font-medium">
		<span class="truncate">{userName(user)}</span>
		<Badge tone={user.role === 'admin' ? 'accent' : 'neutral'}>
			{user.role === 'admin' ? 'Admin' : 'Member'}
		</Badge>
		{#if self}<Badge>You</Badge>{/if}
		{#if user.status === 'disabled'}<Badge tone="danger">Disabled</Badge>{/if}
	</span>
	<span class="text-sm text-muted-fg">
		{#if user.lastLoginAt}Last signed in <RelativeTime at={user.lastLoginAt} />{:else}Never signed
			in{/if}
	</span>
	{#snippet actions()}
		{#if !self}
			{#if user.status === 'active'}
				<Button size="sm" variant="outline" onclick={ondisable}>Disable</Button>
			{/if}
			<Button size="sm" variant="ghost" onclick={onremove}>Remove</Button>
		{/if}
	{/snippet}
</ListItem>
