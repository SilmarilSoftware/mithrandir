<script lang="ts">
	// The Mithrandir mark: the carved rune, in the text colour. The favicon and
	// app icons in static/brand use the same shape on a linen tile. Decorative,
	// so hidden from screen readers; the name beside it carries the meaning.
	let { class: className = '' }: { class?: string } = $props();
</script>

<svg
	xmlns="http://www.w3.org/2000/svg"
	viewBox="0 0 128 128"
	aria-hidden="true"
	class={className}
	data-testid="brand-rune"
>
	<path
		fill="currentColor"
		transform="translate(8 0)"
		d="M50 12Q49 9 47 10Q44 10 44 14L43 66 20 87Q17 90 19 92Q21 93 24 90L43 76 43 111Q44 118 47 118Q50 118 50 112L52 70 96 31Q99 28 97 27Q95 26 92 28L52 59 52 45 88 16Q91 14 89 12Q88 11 85 13L52 36Z"
	/>
</svg>
