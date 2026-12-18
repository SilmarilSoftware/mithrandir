<script lang="ts">
	import { cn } from '#lib/utils.ts';
	import { dismiss, toasts } from './toast.svelte';

	const tones = { info: 'border', success: 'border-success', danger: 'border-danger' };
</script>

<div
	role="status"
	aria-live="polite"
	class="fixed right-4 bottom-[calc(4.5rem+env(safe-area-inset-bottom))] z-50 md:bottom-4 flex w-[min(24rem,calc(100%-2rem))] flex-col gap-2"
>
	{#each toasts as t (t.id)}
		<div
			class={cn(
				'flex items-start gap-3 rounded-lg border bg-surface p-3 text-sm shadow-lg',
				tones[t.tone]
			)}
		>
			<p class="min-w-0 flex-1 wrap-anywhere">{t.message}</p>
			<button
				type="button"
				class="-m-1.5 grid size-9 place-items-center rounded-md text-muted-fg hover:bg-raised hover:text-fg"
				aria-label="Dismiss"
				onclick={() => dismiss(t.id)}
			>
				✕
			</button>
		</div>
	{/each}
</div>
