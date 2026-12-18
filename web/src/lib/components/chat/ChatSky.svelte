<script lang="ts">
	import Wizard from '../shell/Wizard.svelte';
</script>

<!-- A clearing in the hills, with the app's mark against the last light. -->
<div aria-hidden="true" class="relative mx-auto w-full max-w-xl select-none">
	<svg viewBox="0 0 640 148" fill="var(--silhouette)" class="w-full">
		<defs>
			<radialGradient id="chat-haze">
				<stop stop-color="var(--horizon)" />
				<stop offset=".56" stop-color="var(--dusk)" stop-opacity=".65" />
				<stop offset="1" stop-color="var(--dusk)" stop-opacity="0" />
			</radialGradient>
			<linearGradient id="chat-light" x2="0" y2="1">
				<stop stop-color="var(--sun)" />
				<stop offset="1" stop-color="var(--horizon)" />
			</linearGradient>
			<path
				id="chat-pine"
				d="M0 0l-4 13 2-1-5 9 3-1-6 10 4-1-8 14 4-2-7 11 16-2v5h2v-5l16 2-8-12 4 3-8-14 4 1-6-10 3 1-5-9 2 1Z"
			/>
			<g id="chat-wood">
				<use href="#chat-pine" transform="translate(0 16) scale(.72)" />
				<use href="#chat-pine" transform="translate(12 10) scale(.9)" />
				<use href="#chat-pine" transform="translate(22 21) scale(.67)" />
				<use href="#chat-pine" transform="translate(36 -4)" />
				<use href="#chat-pine" transform="translate(48 10) scale(.8)" />
			</g>
			<path id="chat-star" d="M0-7Q1-1 5 0Q1 1 0 7Q-1 1-5 0Q-1-1 0-7" />
		</defs>
		<ellipse cx="320" cy="98" rx="300" ry="100" fill="url(#chat-haze)" />
		<circle cx="320" cy="72" r="45" fill="url(#chat-light)" />
		<g fill="var(--sun)">
			<use href="#chat-star" x="195" y="39" />
			<use href="#chat-star" x="438" y="48" />
			<use href="#chat-star" x="386" y="21" />
			<path d="M212 60l62-35-56 35zm177-9 20-11-17 11z" />
			<path
				stroke="var(--sun)"
				stroke-width="2.3"
				stroke-linecap="round"
				d="M242 38h0m-76 16h0m83 6h0m11-40h0m98 12h0m40 29h0m65-25h0m-51-4h0m69 21h0"
			/>
			<path
				opacity=".6"
				d="m142 70 22-4 10 1 4-1 39 4zm217 9 29-3 6-3 9 1 12 3 24 2zm-146 1 37-2 7-2 25 4Z"
			/>
		</g>
		<path
			fill="var(--dusk)"
			d="M24 87 121 54l53 32 29-12 8 5 14-4 48 28 20-8 43 14 31-19 7 3 41-25 6 3 28-13 12 8 9-3 31 15 34-32 44 22 24-7 37 26v70H0Z"
		/>
		<path
			fill="var(--horizon)"
			d="m121 54 53 32-24-8-8 1-9-8 2 8zm82 20 3 12-7-3-10 6 1-5-16 2zm246-16-31 25 8-14-17 4 12-2zm86-12-31 39 6-4-6 16-30-1 27-18z"
		/>
		<path
			opacity=".52"
			d="M0 68l84 29 41-27 37 25 21-4 19 9 13-4 34 10 18-3 44 12 33-10 32-2 19-13 10 3 57-21 34 18 45-22 30 16 69-17v92H0Z"
		/>
		<path fill="var(--horizon)" d="m233 107 172-2-97 10 29 4-26 4 18 5-61-2 28-7-12-4 15-3z" />
		<path
			opacity=".8"
			d="M0 55l100 38 20-4 56 14 39-2 17 10 57 6-34 14 77 7 38-18 53-13 25 1 40-17 34 7 63-35 55 12v74H0Z"
		/>
		<use href="#chat-wood" transform="translate(145 80) scale(.68)" />
		<use href="#chat-wood" transform="translate(181 90) scale(.52)" />
		<use href="#chat-wood" transform="translate(509 63) scale(.9)" />
		<use href="#chat-wood" transform="translate(473 84) scale(.6)" />
		<use href="#chat-wood" transform="translate(443 90) scale(.48)" />
		<path d="M0 54l96 31 45 22 60 4 68 24 132-7 61-21 66-5 112-38v86H0Z" />
	</svg>
	<Wizard class="absolute top-[28%] left-1/2 w-[9.7%] -translate-x-1/2 text-[var(--silhouette)]" />
</div>

<style>
	svg {
		mask-image: radial-gradient(ellipse 50% 65% at 50% 40%, black 49%, transparent 100%);
	}
</style>
