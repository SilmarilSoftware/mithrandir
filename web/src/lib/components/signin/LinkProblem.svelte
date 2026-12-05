<script lang="ts">
	import { resolve } from '$app/paths';
	import { buttonVariants } from '../ui/button';

	// A link or address that cannot be used: what went wrong, what to do
	// next, and, unless this is the sign-in page, a way to it.
	let {
		title,
		help,
		signInLink = true
	}: { title: string; help: string; signInLink?: boolean } = $props();
</script>

<div class="flex flex-col gap-4">
	<div role="alert" class="flex flex-col gap-1 rounded-md bg-danger-soft px-4 py-3 text-sm">
		<p class="font-medium text-danger">{title}</p>
		<p class="text-fg">{help}</p>
	</div>
	{#if signInLink}
		<a href={resolve('/signin')} class={buttonVariants({ variant: 'outline' })}>Go to sign in</a>
	{/if}
</div>
