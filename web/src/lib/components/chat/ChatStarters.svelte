<script lang="ts">
	import { plainMentions } from './mentions';

	let {
		mediaType,
		owner,
		demoPrompts,
		onsuggest,
		disabled
	}: {
		mediaType?: string;
		owner: boolean;
		demoPrompts?: string[];
		onsuggest: (prompt: string) => void;
		disabled: boolean;
	} = $props();

	const types = {
		discover: {
			title: 'Find something to watch',
			icon: 'M21 21l-4.6-4.6M18 10a8 8 0 1 1-16 0 8 8 0 0 1 16 0ZM8 6.6l5 3.4-5 3.4Z'
		},
		collection: {
			title: 'Build a collection',
			icon: 'M12 3 2 8l10 5 10-5zM2 12l10 5 10-5M2 16l10 5 10-5'
		},
		playlist: { title: 'Build a playlist', icon: 'M3 5h17M3 10h11M3 15h7M3 20h7M15 13v8l7-4z' },
		organize: {
			title: 'Organize my library',
			icon: 'M3 4h4v16H3zM10 4h3v16h-3zM15 5l3-1 4 15-3 1Z'
		},
		expand: {
			title: 'Expand a collection',
			icon: 'M12 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v6M7 8h8M7 12h4m3 5h8m-4-4v8'
		}
	};

	function idea(type: keyof typeof types, prompt: string) {
		return { ...types[type], prompt };
	}

	function demoIdea(prompt: string) {
		if (prompt.includes('](output:')) return idea('expand', prompt);
		if (/playlist/i.test(prompt)) return idea('playlist', prompt);
		if (/collection/i.test(prompt)) return idea('collection', prompt);
		return idea('discover', prompt);
	}

	const shows = $derived(mediaType === 'show');
	const ideas = $derived(
		demoPrompts
			? demoPrompts.map(demoIdea)
			: [
					idea('discover', shows ? 'A show for tonight' : 'A thriller for tonight'),
					owner
						? idea(
								'collection',
								shows
									? 'Make a collection of sci-fi shows'
									: 'Make a collection of space documentaries'
							)
						: idea(
								'playlist',
								shows ? 'Make a playlist of crime dramas' : 'Make me a playlist for movie night'
							),
					idea(
						'organize',
						owner
							? `Which ${shows ? 'shows' : 'movies'} are missing from a collection?`
							: `Group my ${shows ? 'shows' : 'movies'} by mood for a playlist`
					)
				]
	);
</script>

{#if ideas.length}
	<div class="@container mt-4" role="group" aria-label="Suggestions">
		<div
			class={['grid gap-2 @xl:gap-3', ideas.length === 3 ? '@xl:grid-cols-3' : '@xl:grid-cols-2']}
		>
			{#each ideas as item (item.prompt)}
				<button
					type="button"
					{disabled}
					class={[
						'group relative flex min-w-0 items-center gap-3 rounded-md border bg-surface/60 px-3 py-2.5 text-left transition-colors hover:border-accent/60 hover:bg-surface focus-visible:bg-surface @xl:p-4',
						ideas.length === 3 && '@xl:flex-col @xl:items-start'
					]}
					onclick={() => onsuggest(item.prompt)}
				>
					<svg
						aria-hidden="true"
						class="size-5 shrink-0 text-accent @xl:size-6"
						viewBox="0 0 24 24"
						fill="none"
						stroke="currentColor"
						stroke-width="1.65"
						stroke-linejoin="round"
						stroke-linecap="round"
					>
						<path d={item.icon} />
					</svg>
					<span class="flex min-w-0 flex-1 flex-col gap-0.5 wrap-anywhere @xl:gap-1">
						<span class="text-sm font-semibold tracking-tight @xl:text-base">{item.title}</span>
						<span class="text-xs leading-snug text-muted-fg @xl:text-sm">
							{plainMentions(item.prompt)}
						</span>
					</span>
					<svg
						aria-hidden="true"
						class={[
							'size-4 shrink-0 text-muted-fg group-hover:text-accent',
							ideas.length === 3 && '@xl:absolute @xl:top-4 @xl:right-4'
						]}
						viewBox="0 0 24 24"
						fill="none"
						stroke="currentColor"
						stroke-width="1.8"
						stroke-linecap="round"
						stroke-linejoin="round"
					>
						<path d="M5 19 19 5M6 5h13v13" />
					</svg>
				</button>
			{/each}
		</div>
	</div>
{/if}
