<script lang="ts">
	import { Popover } from 'bits-ui';
	import { resolve } from '$app/paths';
	import { nouns } from '#lib/library/nouns.ts';
	import { contextRows, hotAt, trimNote, type ChatContext, type ContextRow } from './context';

	// How full this chat is, under the chat box: a small gauge and percent that opens
	// what the next message sends. Everyone sees shares of the room; an admin
	// also sees the estimated tokens, the model's window and where to set it.
	// The gauge turns coral from hotAt, and a full chat says what it gave up.
	let {
		usage,
		admin = false,
		mediaType
	}: {
		/** How the next message fills the window, from the conversation's detail. */
		usage: ChatContext;
		admin?: boolean;
		/** The chat's library type, for its word for items. */
		mediaType?: string;
	} = $props();

	let open = $state(false);
	const hot = $derived(usage.percent >= hotAt);
	const rows = $derived(contextRows(usage));
	const note = $derived(trimNote(usage, nouns(mediaType).many));
	const tokens = (n: number) => n.toLocaleString('en-US');

	// The gauge's ring: r 7 in a 20 unit box.
	const circumference = 2 * Math.PI * 7;

	const swatch: Record<ContextRow['tone'], string> = {
		instructions: 'bg-chart-4',
		words: 'bg-chart-2',
		tools: 'bg-chart-1',
		free: 'bg-raised ring-1 ring-border ring-inset',
		reserved: 'ring-1 ring-border ring-inset'
	};
	// What is kept back is striped, as room that is not free.
	const hatch = 'repeating-linear-gradient(135deg, var(--border) 0 2px, transparent 2px 5px)';
	const fill = (tone: ContextRow['tone']) => (tone === 'reserved' ? hatch : undefined);
</script>

<Popover.Root bind:open>
	<Popover.Trigger
		aria-label={`Context ${usage.percent}% full`}
		title="How full this chat is"
		class={[
			'flex h-8 shrink-0 items-center gap-1.5 rounded-md px-2 text-xs tabular-nums hover:bg-raised aria-expanded:bg-raised',
			hot ? 'font-semibold text-accent' : 'text-muted-fg'
		]}
	>
		<svg aria-hidden="true" viewBox="0 0 20 20" class="size-4.5 -rotate-90">
			<circle
				cx="10"
				cy="10"
				r="7"
				fill="none"
				stroke="currentColor"
				stroke-width="3"
				opacity="0.32"
			/>
			<circle
				cx="10"
				cy="10"
				r="7"
				fill="none"
				stroke="currentColor"
				stroke-width="3"
				stroke-dasharray={`${(circumference * usage.percent) / 100} ${circumference}`}
			/>
		</svg>
		{usage.percent}%
	</Popover.Trigger>
	<Popover.Portal>
		<Popover.Content
			aria-label="Context"
			side="top"
			align="end"
			sideOffset={8}
			collisionPadding={12}
			class="z-[60] flex w-90 max-w-[calc(100vw-1.5rem)] flex-col gap-3.5 rounded-lg border bg-surface p-4 text-fg shadow-lg outline-none"
		>
			<div class="flex items-baseline justify-between gap-3">
				<h3 class="text-base font-semibold">Context</h3>
				<span class={['text-sm font-semibold', hot ? 'text-accent' : 'text-muted-fg']}>
					{usage.percent}% full
				</span>
			</div>
			<p class="-mt-2 text-xs text-muted-fg">What Mithrandir sends with your next message</p>
			<div aria-hidden="true" class="flex h-2.5 gap-1">
				<div
					class="flex overflow-hidden rounded-full"
					style:flex-grow={usage.instructions + usage.room}
				>
					{#each rows.slice(0, 4) as r (r.tone)}
						<span class={['h-full', swatch[r.tone]]} style:flex-grow={r.tokens}></span>
					{/each}
				</div>
				<span
					class={['rounded-full', swatch.reserved]}
					style:flex-grow={usage.reserved}
					style:background={hatch}
				></span>
			</div>
			<ul aria-label="How it is used" class="flex flex-col gap-1 text-sm">
				{#each rows as r (r.tone)}
					<li class="flex items-center gap-2.5 py-0.5">
						<span
							aria-hidden="true"
							class={['size-2.5 shrink-0 rounded-[3px]', swatch[r.tone]]}
							style:background={fill(r.tone)}
						></span>
						<span class="min-w-0 flex-1">
							{r.label}
							{#if r.detail}<span class="block text-xs text-muted-fg">{r.detail}</span>{/if}
						</span>
						<span class="text-muted-fg tabular-nums">
							{#if admin}{tokens(r.tokens)}{:else if r.share !== undefined}{r.share}%{/if}
						</span>
					</li>
				{/each}
			</ul>
			{#if note}
				<p role="status" class="rounded-md bg-accent/12 px-3 py-2.5 text-xs leading-relaxed">
					{note}
				</p>
				<a
					href={resolve('chat')}
					onclick={() => (open = false)}
					class="inline-flex h-10 items-center gap-1.5 self-start rounded-md border bg-surface px-3.5 text-sm font-medium hover:bg-muted"
				>
					<svg
						aria-hidden="true"
						viewBox="0 0 24 24"
						class="size-4"
						fill="none"
						stroke="currentColor"
						stroke-width="2"
						stroke-linecap="round"
					>
						<path d="M12 5v14M5 12h14" />
					</svg>
					Start a new chat
				</a>
			{:else}
				<p class="text-xs leading-relaxed text-muted-fg">
					When it fills, older search results shrink to their titles first, then the oldest messages
					go. A new chat starts empty.
				</p>
			{/if}
			{#if admin}
				<div class="flex flex-col gap-1.5 border-t pt-2.5 text-xs text-muted-fg">
					{#if !usage.windowSet}
						<p>
							Its provider has no context window set, so Mithrandir assumes {tokens(usage.window)} tokens.
						</p>
					{/if}
					<p class="flex flex-wrap justify-between gap-x-3 gap-y-1">
						<span>{usage.model} · {tokens(usage.window)}-token window, estimated</span>
						<a href={resolve('settings/models')} class="underline hover:text-fg">
							Settings › AI models
						</a>
					</p>
				</div>
			{/if}
		</Popover.Content>
	</Popover.Portal>
</Popover.Root>
