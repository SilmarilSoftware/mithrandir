<script lang="ts">
	import ErrorState from '$lib/components/shell/ErrorState.svelte';
	import PageHeader from '$lib/components/shell/PageHeader.svelte';
	import UserAdmin from '$lib/components/users/UserAdmin.svelte';

	let { data } = $props();
</script>

<PageHeader
	title="People"
	description="Invite people to this Mithrandir and manage who can sign in."
/>
{#if data.failure}
	<ErrorState message={data.failure} />
{:else}
	<UserAdmin users={data.users} invitations={data.invitations} />
{/if}
