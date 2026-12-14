<script lang="ts">
	import type { ChatModel } from './data';

	// The open list of chat models the admin offers: name, the admin's short
	// note, where it runs, a tick on the current one.
	let {
		models,
		current,
		admin = false,
		class: className = ''
	}: { models: ChatModel[]; current: string; admin?: boolean; class?: string } = $props();
</script>

<div
	role="menu"
	aria-label="Chat model"
	class={['z-40 flex flex-col rounded-lg border bg-surface p-1.5 text-left shadow-lg', className]}
>
	{#each models as m (m.id)}
		<button
			type="button"
			role="menuitemradio"
			aria-checked={m.id === current}
			class="flex items-center gap-3 rounded-md px-3 py-2.5 text-left hover:bg-raised aria-checked:bg-raised/60"
		>
			<span class="flex min-w-0 flex-1 flex-col gap-0.5">
				<span class="flex items-center gap-2 text-sm font-medium text-fg">
					{m.name}
					{#if m.isDefault}<span class="text-xs font-normal text-muted-fg">Default</span>{/if}
				</span>
				<span class="truncate text-xs text-muted-fg">
					{m.note} · {m.local ? 'Runs on your network' : `${m.provider} cloud`}
				</span>
			</span>
			{#if m.id === current}
				<svg
					aria-hidden="true"
					viewBox="0 0 24 24"
					class="size-4 shrink-0 text-accent"
					fill="none"
					stroke="currentColor"
					stroke-width="2.5"
					stroke-linecap="round"
					stroke-linejoin="round"
				>
					<path d="M5 12.5l4.5 4.5L19 7.5" />
				</svg>
			{/if}
		</button>
	{/each}
	<p class="mt-1 border-t px-3 pt-2.5 pb-1.5 text-xs text-muted-fg">
		{#if admin}
			Pick which models people see in <span class="text-fg underline">Settings › AI models</span>.
		{:else}
			Cloud models send your chat to their provider. Your next reply uses the model you pick.
		{/if}
	</p>
</div>
