<script lang="ts">
	import Button from '#lib/components/ui/Button.svelte';
	import Dialog from '#lib/components/ui/Dialog.svelte';
	import List from '#lib/components/ui/List.svelte';
	import ListItem from '#lib/components/ui/ListItem.svelte';
	import RelativeTime from '#lib/components/poster/RelativeTime.svelte';
	import { toast } from '#lib/components/ui/toast.svelte.ts';
	import EmptyState from '#lib/components/shell/EmptyState.svelte';
	import ErrorState from '#lib/components/shell/ErrorState.svelte';
	import InviteLink from './InviteLink.svelte';
	import UserRow from './UserRow.svelte';
	import { UserDirectory, userName, type Invitation, type User } from './directory.svelte';

	let { users, invitations }: { users: User[]; invitations: Invitation[] } = $props();

	// svelte-ignore state_referenced_locally
	const directory = new UserDirectory(users, invitations);

	let failure = $state('');

	// The action waiting for confirmation in the dialog, and why it last failed.
	type Pending = { action: 'disable' | 'purge'; user: User };
	let pending = $state<Pending | undefined>();
	let confirmOpen = $state(false);
	let confirmFailure = $state('');
	let busy = $state(false);

	const confirmCopy = {
		disable: {
			title: (u: User) => `Disable ${userName(u)}?`,
			description: 'This signs them out everywhere and stops them signing in again.',
			button: 'Disable user'
		},
		purge: {
			title: (u: User) => `Remove ${userName(u)}?`,
			description:
				'This deletes the user and everything they own in Mithrandir. It cannot be undone.',
			button: 'Remove for good'
		}
	};

	function ask(action: Pending['action'], user: User) {
		pending = { action, user };
		confirmFailure = '';
		confirmOpen = true;
	}

	async function confirm() {
		if (!pending) return;
		const { action, user } = pending;
		busy = true;
		confirmFailure =
			action === 'disable' ? await directory.disable(user.id) : await directory.purge(user.id);
		busy = false;
		if (confirmFailure) return;
		confirmOpen = false;
		toast(`${action === 'disable' ? 'Disabled' : 'Removed'} ${userName(user)}.`, 'success');
	}

	async function invite() {
		failure = await directory.invite();
	}

	async function revoke(id: string) {
		failure = await directory.revoke(id);
	}
</script>

<div class="flex flex-col gap-6">
	{#if failure}<ErrorState message={failure} />{/if}

	<section class="flex flex-col gap-3">
		<div class="flex items-center justify-between gap-2">
			<h3 class="text-lg font-semibold">Invitations</h3>
			<Button onclick={invite}>Create invitation link</Button>
		</div>
		{#if directory.newLink}<InviteLink link={directory.newLink} />{/if}
		{#if directory.invitations.length === 0}
			<EmptyState title="No open invitations">
				An invitation link lets one person sign in with Plex within 24 hours.
			</EmptyState>
		{:else}
			<List label="Invitations">
				{#each directory.invitations as inv (inv.id)}
					<ListItem label="Invitation {inv.id}">
						<span class="text-sm">Expires <RelativeTime at={inv.expiresAt} /></span>
						{#snippet actions()}
							<Button size="sm" variant="ghost" onclick={() => revoke(inv.id)}>Revoke</Button>
						{/snippet}
					</ListItem>
				{/each}
			</List>
		{/if}
	</section>

	<section class="flex flex-col gap-3">
		<h3 class="text-lg font-semibold">Users</h3>
		<List label="Users">
			{#each directory.users as user (user.id)}
				<UserRow
					{user}
					ondisable={() => ask('disable', user)}
					onremove={() => ask('purge', user)}
				/>
			{/each}
		</List>
	</section>
</div>

{#if pending}
	{const copy = $derived(confirmCopy[pending.action])}
	<Dialog bind:open={confirmOpen} title={copy.title(pending.user)} description={copy.description}>
		{#if confirmFailure}
			<p role="alert" class="text-sm text-danger">{confirmFailure}</p>
		{/if}
		{#snippet footer()}
			<Button variant="ghost" onclick={() => (confirmOpen = false)}>Cancel</Button>
			<Button variant="danger" disabled={busy} onclick={confirm}>{copy.button}</Button>
		{/snippet}
	</Dialog>
{/if}
