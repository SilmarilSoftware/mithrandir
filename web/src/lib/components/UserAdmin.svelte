<script lang="ts">
	import { api, problemDetail } from '$lib/api/client';
	import type { components } from '$lib/api/schema';

	type User = components['schemas']['AdminUser'];
	type Invitation = components['schemas']['Invitation'];

	let { users, invitations }: { users: User[]; invitations: Invitation[] } = $props();

	// Local copies the actions below change; the props are the first load.
	// svelte-ignore state_referenced_locally
	let userRows = $state([...users]);
	// svelte-ignore state_referenced_locally
	let invitationRows = $state([...invitations]);
	let newLink = $state('');
	let confirmPurge = $state('');
	let failure = $state('');

	const button =
		'rounded border border-neutral-300 px-3 py-1 text-sm hover:bg-neutral-100 disabled:opacity-60';

	async function invite() {
		failure = newLink = '';
		const { data, error } = await api.POST('/api/v1/admin/invitations');
		if (!data) return (failure = problemDetail(error, 'Could not create an invitation.'));
		newLink = location.origin + data.path;
		invitationRows.push({ id: data.id, expiresAt: data.expiresAt });
	}

	async function revoke(id: string) {
		failure = '';
		const { error } = await api.DELETE('/api/v1/admin/invitations/{id}', {
			params: { path: { id } }
		});
		if (error) return (failure = problemDetail(error, 'Could not revoke the invitation.'));
		invitationRows = invitationRows.filter((i) => i.id !== id);
	}

	async function disable(user: User) {
		failure = '';
		const { error } = await api.POST('/api/v1/admin/users/{id}/disable', {
			params: { path: { id: user.id } }
		});
		if (error) return (failure = problemDetail(error, 'Could not disable this user.'));
		user.status = 'disabled';
	}

	async function purge(user: User) {
		failure = '';
		confirmPurge = '';
		const { error } = await api.DELETE('/api/v1/admin/users/{id}', {
			params: { path: { id: user.id } }
		});
		if (error) return (failure = problemDetail(error, 'Could not remove this user.'));
		userRows = userRows.filter((u) => u.id !== user.id);
	}

	const when = (t: string) => new Date(t).toLocaleString();
</script>

{#if failure}
	<p role="alert" class="text-red-700">{failure}</p>
{/if}

<h3 class="text-lg font-semibold">Invitations</h3>
<p class="text-neutral-600">
	An invitation link lets one person sign in with Plex within 24 hours.
</p>
<div>
	<button type="button" class={button} onclick={invite}>Create invitation link</button>
</div>
{#if newLink}
	<p class="text-sm">
		Send this link now; it is shown only once:
		<code class="break-all" data-testid="invitation-link">{newLink}</code>
	</p>
{/if}
<ul class="flex flex-col gap-2">
	{#each invitationRows as inv (inv.id)}
		<li aria-label="Invitation {inv.id}" class="flex items-center gap-3 rounded border p-3">
			<span class="flex-1 text-sm">Expires {when(inv.expiresAt)}</span>
			<button type="button" class={button} onclick={() => revoke(inv.id)}>Revoke</button>
		</li>
	{:else}
		<li class="text-sm text-neutral-600">No open invitations.</li>
	{/each}
</ul>

<h3 class="text-lg font-semibold">Users</h3>
<ul class="flex flex-col gap-2">
	{#each userRows as user (user.id)}
		<li aria-label={user.username} class="flex flex-wrap items-center gap-3 rounded border p-3">
			<div class="flex min-w-0 flex-1 flex-col">
				<span class="truncate font-medium">{user.displayName || user.username}</span>
				<span class="text-sm text-neutral-600">
					{user.role === 'admin' ? 'Admin' : 'Member'}{user.status === 'disabled'
						? ' · Disabled'
						: ''}
				</span>
			</div>
			{#if user.status === 'active'}
				<button type="button" class={button} onclick={() => disable(user)}>Disable</button>
			{/if}
			{#if confirmPurge === user.id}
				<button type="button" class="{button} text-red-700" onclick={() => purge(user)}>
					Remove for good
				</button>
			{:else}
				<button type="button" class={button} onclick={() => (confirmPurge = user.id)}>
					Remove
				</button>
			{/if}
		</li>
	{/each}
</ul>
