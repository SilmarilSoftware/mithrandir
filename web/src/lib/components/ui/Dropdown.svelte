<script lang="ts" module>
	/**
	 * One choice in a dropdown. tag is a quiet word beside the label, such as
	 * Default; detail is a quiet second line under it.
	 */
	export type DropdownOption = {
		value: string;
		label: string;
		tag?: string;
		detail?: string;
		disabled?: boolean;
	};
	/** Choices under a heading, such as the libraries of one server. */
	export type DropdownGroup = { heading: string; options: DropdownOption[] };
</script>

<script lang="ts">
	import { Select } from 'bits-ui';
	import type { Snippet } from 'svelte';
	import { cn } from '#lib/utils.ts';

	// Every dropdown in the app: a button that shows the current choice and
	// opens a list styled like the app's menus (rounded, a quiet highlight, a
	// coral tick on the current choice, an optional second line). Pass
	// options, or groups for headed sections. look picks the button: a form
	// field, a pill such as the library in the chat box, or quiet text such
	// as the chat model under the chat box. shown replaces the picked option's label
	// on the button, such as "Movies · 1036 films". footer is a quiet note
	// under the choices.
	let {
		value,
		options = [],
		groups = [],
		label,
		onpick,
		placeholder = '',
		shown = '',
		description = '',
		look = 'field',
		disabled = false,
		align = 'start',
		footer,
		class: className = ''
	}: {
		/** The picked option's value, or '' for none. */
		value: string;
		options?: DropdownOption[];
		groups?: DropdownGroup[];
		/** The dropdown's accessible name. */
		label: string;
		onpick: (value: string) => void;
		/** The button's text while nothing is picked. */
		placeholder?: string;
		shown?: string;
		/** Read out after the name, such as the picked library's film count. */
		description?: string;
		look?: 'field' | 'pill' | 'quiet';
		disabled?: boolean;
		/** Which edge of the button the open list lines up with. */
		align?: 'start' | 'end';
		/** A quiet note under the choices, such as where they send your words. */
		footer?: Snippet;
		/** Classes for the button, merged over its look. */
		class?: string;
	} = $props();

	const descriptionId = $props.id();
	const all = $derived([...options, ...groups.flatMap((g) => g.options)]);
	const picked = $derived(all.find((o) => o.value === value));
	const text = $derived(shown || picked?.label || placeholder);

	const looks = {
		field:
			'flex h-9 w-full min-w-0 items-center gap-2 rounded-md border bg-surface px-3 text-left text-sm',
		pill: 'inline-flex h-11 max-w-48 min-w-0 shrink items-center gap-1.5 rounded-xl bg-raised px-3 text-sm font-medium',
		quiet:
			'inline-flex h-11 max-w-44 min-w-0 items-center gap-1.5 rounded-xl px-2.5 text-sm font-medium hover:bg-raised data-[state=open]:bg-raised sm:max-w-64'
	};
</script>

{#snippet item(o: DropdownOption)}
	<Select.Item
		value={o.value}
		label={o.label}
		disabled={o.disabled}
		aria-disabled={o.disabled || undefined}
		class="flex cursor-pointer items-center gap-3 rounded-md px-3 py-2 text-sm outline-none select-none data-disabled:cursor-default data-disabled:opacity-50 data-highlighted:bg-raised"
	>
		{#snippet children({ selected })}
			<span class="flex min-w-0 flex-1 flex-col gap-0.5">
				<span class="flex min-w-0 items-baseline gap-2">
					<span class={['wrap-anywhere', selected && 'font-medium']}>{o.label}</span>
					{#if o.tag}<span class="shrink-0 text-xs text-muted-fg">{o.tag}</span>{/if}
				</span>
				{#if o.detail}<span class="truncate text-xs text-muted-fg">{o.detail}</span>{/if}
			</span>
			<svg
				aria-hidden="true"
				viewBox="0 0 24 24"
				class={['size-4 shrink-0 text-accent', !selected && 'invisible']}
				fill="none"
				stroke="currentColor"
				stroke-width="2.5"
				stroke-linecap="round"
				stroke-linejoin="round"
			>
				<path d="M5 12.5l4.5 4.5L19 7.5" />
			</svg>
		{/snippet}
	</Select.Item>
{/snippet}

{#snippet chevron(up = false)}
	<svg
		aria-hidden="true"
		class={['size-3.5 shrink-0 text-muted-fg', up && 'rotate-180']}
		viewBox="0 0 24 24"
		fill="none"
		stroke="currentColor"
		stroke-width="2.2"
		stroke-linecap="round"
		stroke-linejoin="round"
	>
		<path d="m6 9 6 6 6-6" />
	</svg>
{/snippet}

<!-- Keep the keyboard highlight clear of the sticky group heading. -->
<Select.Root
	type="single"
	{value}
	scrollAlignment={groups.length ? 'center' : 'nearest'}
	onValueChange={(v) => v !== value && onpick(v)}
	{disabled}
	items={all.map((o) => ({ value: o.value, label: o.label, disabled: o.disabled }))}
>
	<Select.Trigger
		aria-label={label}
		aria-describedby={description ? descriptionId : undefined}
		class={cn(
			looks[look],
			'cursor-pointer focus-visible:outline-2 focus-visible:outline-ring disabled:cursor-default disabled:opacity-50',
			className
		)}
	>
		<span class={['flex-1 truncate', !picked && !shown && 'text-muted-fg']}>{text}</span>
		{#if description}<span class="sr-only" id={descriptionId}>{description}</span>{/if}
		{@render chevron()}
	</Select.Trigger>
	<Select.Portal>
		<!-- Above dialogs (z-50), so a dropdown in a dialog opens over it. -->
		<Select.Content
			sideOffset={6}
			collisionPadding={12}
			{align}
			class="z-[60] max-h-[min(26rem,var(--bits-floating-available-height))] w-max max-w-[min(24rem,calc(100vw-1.5rem))] min-w-[max(12rem,var(--bits-floating-anchor-width))] overflow-y-auto rounded-lg border bg-surface p-1.5 text-fg shadow-lg outline-none"
		>
			<Select.ScrollUpButton class="grid h-5 place-items-center">
				{@render chevron(true)}
			</Select.ScrollUpButton>
			<Select.Viewport class="overscroll-contain">
				{#each options as o (o.value)}{@render item(o)}{/each}
				{#each groups as g (g.heading)}
					<Select.Group>
						<Select.GroupHeading
							class="sticky top-0 bg-surface px-3 py-2 text-xs font-semibold wrap-anywhere text-muted-fg"
						>
							{g.heading}
						</Select.GroupHeading>
						{#each g.options as o (o.value)}{@render item(o)}{/each}
					</Select.Group>
				{/each}
			</Select.Viewport>
			<Select.ScrollDownButton class="grid h-5 place-items-center">
				{@render chevron()}
			</Select.ScrollDownButton>
			{#if footer}
				<div class="mt-1 border-t px-3 pt-2.5 pb-1.5 text-xs text-muted-fg">
					{@render footer()}
				</div>
			{/if}
		</Select.Content>
	</Select.Portal>
</Select.Root>
