<script lang="ts">
	import { fullTime, relativeTime } from '#lib/time.ts';

	// A time as "2 minutes ago", with the full date and time on hover. `now`
	// is the clock; tests pass a fixed one.
	let { at, now = () => new Date() }: { at: Date | string; now?: () => Date } = $props();

	const date = $derived(typeof at === 'string' ? new Date(at) : at);
	const valid = $derived(!Number.isNaN(date.getTime()));
</script>

{#if valid}
	<time datetime={date.toISOString()} title={fullTime(date)}>{relativeTime(date, now())}</time>
{/if}
