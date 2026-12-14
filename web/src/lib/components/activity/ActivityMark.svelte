<script lang="ts">
	import type { Mark } from '#lib/activity/activity.ts';

	// The round mark beside an activity entry. Films joining read in coral,
	// as additions do everywhere; every other change is quiet.
	let { mark }: { mark: Mark } = $props();

	const paths: Record<Mark, string> = {
		add: 'M12 6v12M6 12h12',
		remove: 'M6 12h12',
		change: 'M8 5v8M4 9h8M13 17h7',
		sync: 'M5 9a7 7 0 0 1 12-3l2 2M19 4v4h-4M19 15a7 7 0 0 1-12 3l-2-2M5 20v-4h4',
		delete: 'M7 7l10 10M17 7 7 17',
		rule: 'M13 3 6 13h6l-1 8 7-10h-6z'
	};
</script>

<span
	aria-hidden="true"
	class={[
		'flex size-8 shrink-0 items-center justify-center rounded-full',
		mark === 'add' ? 'bg-accent text-accent-fg' : 'bg-raised text-muted-fg'
	]}
>
	<svg viewBox="0 0 24 24" class="size-4">
		<path
			d={paths[mark]}
			fill="none"
			stroke="currentColor"
			stroke-width="2.25"
			stroke-linecap="round"
			stroke-linejoin="round"
		/>
	</svg>
</span>
