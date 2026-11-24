<script lang="ts">
	// The catalog has no artwork yet, so this draws a tile from the title. It
	// is the one place to put a real poster image once the API serves one.
	let { title }: { title: string } = $props();

	const initials = $derived(
		title
			.split(/\s+/)
			.filter((w) => /^[\p{L}\p{N}]/u.test(w))
			.slice(0, 2)
			.map((w) => w[0].toUpperCase())
			.join('')
	);
</script>

<div
	aria-hidden="true"
	class="flex aspect-[2/3] w-full items-center justify-center rounded-md bg-muted text-2xl font-semibold text-muted-fg"
>
	{initials}
</div>
