<script lang="ts">
	// An item's poster, served by Mithrandir from the user's Plex server so
	// no Plex URL or token reaches the browser. While it loads, or if it
	// cannot, a tile drawn from the title stands in.
	let { itemId, title }: { itemId: string; title: string } = $props();

	let failed = $state(false);
	let loaded = $state(false);

	const src = (w: number) => `/api/v1/items/${encodeURIComponent(itemId)}/poster?w=${w}`;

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
	class="relative flex aspect-[2/3] w-full items-center justify-center overflow-hidden rounded-md bg-muted text-2xl font-semibold text-muted-fg"
>
	{#if !loaded}
		<span aria-hidden="true">{initials}</span>
	{/if}
	{#if !failed}
		<img
			src={src(320)}
			srcset={`${src(160)} 160w, ${src(320)} 320w, ${src(480)} 480w`}
			sizes="(min-width: 1024px) 20vw, (min-width: 640px) 33vw, 50vw"
			alt=""
			loading="lazy"
			decoding="async"
			class="absolute inset-0 h-full w-full object-cover"
			class:invisible={!loaded}
			onload={() => (loaded = true)}
			onerror={() => (failed = true)}
		/>
	{/if}
</div>
