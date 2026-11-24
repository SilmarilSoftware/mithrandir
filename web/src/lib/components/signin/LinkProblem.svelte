<script lang="ts">
	import { resolve } from '$app/paths';
	import { buttonVariants } from '../ui/button';

	// A setup or invitation link that cannot be used: what went wrong, what to
	// do next, and a way to the ordinary sign-in.
	let { title, help }: { title: string; help: string } = $props();
</script>

<div class="flex flex-col gap-4">
	<div role="alert" class="flex flex-col gap-1 rounded-md bg-danger-soft px-4 py-3 text-sm">
		<p class="font-medium text-danger">{title}</p>
		<p class="text-fg">{help}</p>
	</div>
	<a href={resolve('/signin')} class={buttonVariants({ variant: 'outline' })}>Go to sign in</a>
</div>
