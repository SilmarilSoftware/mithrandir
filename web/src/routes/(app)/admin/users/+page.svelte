<script lang="ts">
	import UserAdmin from '$lib/components/UserAdmin.svelte';

	let { data } = $props();
</script>

<section class="mx-auto flex max-w-2xl flex-col gap-4">
	<h2 class="text-2xl font-semibold">Users and invitations</h2>
	{#if data.failure}
		<p role="alert" class="text-red-700">{data.failure}</p>
	{:else}
		<UserAdmin users={data.users} invitations={data.invitations} />
	{/if}
</section>
