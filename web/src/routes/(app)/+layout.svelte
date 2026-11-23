<script lang="ts">
	import { resolve } from '$app/paths';
	import { signOut } from '$lib/auth';
	import ServerVersion from '$lib/components/ServerVersion.svelte';

	let { data, children } = $props();
</script>

<div class="flex min-h-screen flex-col">
	<header class="flex flex-wrap items-center gap-4 border-b border-neutral-200 px-4 py-3">
		<a href={resolve('/')} class="text-lg font-semibold tracking-tight">Mithrandir</a>
		<nav class="flex flex-1 gap-3 text-sm">
			<a href={resolve('/libraries')} class="hover:underline">Libraries</a>
			<a href={resolve('/servers')} class="hover:underline">Servers</a>
			{#if data.user.role === 'admin'}
				<a href={resolve('/admin/users')} class="hover:underline">Users</a>
			{/if}
		</nav>
		<span class="text-sm text-neutral-600" data-testid="signed-in-user">
			{data.user.displayName || data.user.username}
		</span>
		<button
			type="button"
			class="rounded border border-neutral-300 px-3 py-1 text-sm hover:bg-neutral-100"
			onclick={signOut}
		>
			Sign out
		</button>
	</header>
	<main class="flex-1 p-4">
		{@render children()}
	</main>
	<footer class="px-4 py-2"><ServerVersion /></footer>
</div>
