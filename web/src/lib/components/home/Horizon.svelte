<!-- A sunset behind the mountains, drawn in the current theme. Its edges fade
     into Home, so it needs neither a fixed panel nor space in the reading order. -->
<svg
	aria-hidden="true"
	class="pointer-events-none absolute -z-10"
	viewBox="0 0 700 360"
	fill="var(--silhouette)"
>
	<defs>
		<radialGradient id="sky" cx=".59" cy=".5" r=".5">
			<stop stop-color="var(--horizon)" />
			<stop offset=".4" stop-color="var(--dusk)" />
			<stop offset="1" stop-color="var(--dusk)" stop-opacity="0" />
		</radialGradient>
		<linearGradient id="sun" x2="0" y2="1">
			<stop stop-color="var(--sun)" />
			<stop offset="1" stop-color="var(--horizon)" />
		</linearGradient>
		<path
			id="pine"
			d="M0 0l-3 14 2-1-5 11 3-1-6 11 4-1-7 12 5-2-7 13 6-2-9 14 15-4v9h4v-9l14 4-8-14 5 2-7-13 6 2-8-13 4 2-5-12 3 2-5-12 2 2Z"
		/>
		<g id="grove">
			<use href="#pine" transform="translate(0 18) scale(.78)" />
			<use href="#pine" transform="translate(12 33) scale(.6)" />
			<use href="#pine" transform="translate(23 4)" />
			<use href="#pine" transform="translate(38 24) scale(.75)" />
			<use href="#pine" transform="translate(50 14) scale(.9)" />
		</g>
		<path id="star" d="M0-7Q1-1 5 0Q1 1 0 7Q-1 1-5 0Q-1-1 0-7" />
	</defs>
	<rect width="700" height="360" fill="url(#sky)" />
	<circle cx="405" cy="142" r="59" fill="url(#sun)" />
	<g fill="var(--sun)">
		<use href="#star" x="302" y="84" />
		<use href="#star" x="496" y="57" />
		<use href="#star" x="562" y="110" />
		<path
			stroke="var(--sun)"
			stroke-width="2"
			stroke-linecap="round"
			d="M252 97h0m70-46h0m-46 20h0m83 16h0m31-41h0m86 50h0m-51-35h0m105 20h0m9-49h0m-91-6h0m155 65h0m-405 1h0m106 11h0m213 3h0"
		/>
		<path opacity=".8" d="M307 116l126-66-120 64zm138-31 61-32-58 31z" />
		<path
			opacity=".45"
			d="M210 134q65-2 80-6t22-1l9 1q11 0 17 4l45 2zm198 11 50-3q10-7 24-4l21-7 12 6 43 5-21 2zm-98 9 18-2 19-3 6 1 39 4z"
		/>
	</g>

	<!-- Distant peaks and their sunlit faces. -->
	<path
		fill="var(--dusk)"
		d="M0 202l124-54 20 8 23-9 29 12 36-21 17 6 38-21 31 23 9-2 44 30 37-20 9 4 61-34 11 5 32-20 33 19 17-7 129 58v120H0Z"
	/>
	<path
		fill="var(--horizon)"
		opacity=".65"
		d="M287 123l31 23 9-2 44 30-42-20-9 6-16-20 1 9zm191 1-13 18 6-3-23 18 9-11-40 12zm43-15-14 19-23 12 16-18z"
	/>
	<path
		opacity=".42"
		d="M28 247l116-76 26 5 34-28 20 15 51-9 19 9 8-4 28 14 22 3 39 21 53-20 19 1 31-16 11 3 75-47 23 6 34-11 63 48v199H0Z"
	/>
	<path
		opacity=".66"
		d="M0 195l159-36 14 8 17-4 23 17 26 3 34 25 31-14 25 5 14-8 46 19 16-2 17 4 67-21 66 2 145-26v131H0Z"
	/>
	<path
		fill="var(--horizon)"
		opacity=".7"
		d="M247 219h208l-83 6 17 2-43 5q-5 2 17 6t-12 11q-32 6 45 19l-30 1q-84-12-31-21t-6-14q-31-3 26-9z"
	/>
	<g opacity=".75">
		<use href="#grove" transform="translate(235 179) scale(.55)" />
		<use href="#grove" transform="translate(266 193) scale(.4)" />
		<use href="#grove" transform="translate(288 204) scale(.28)" />
		<use href="#grove" transform="translate(537 150) scale(.75)" />
		<use href="#grove" transform="translate(512 178) scale(.45)" />
		<path d="M0 180l239 28 93 18-40 5 35 12-27 4 53 23H0Zm700-34-163 46-65 16-86 16 73 8 241-9z" />
	</g>

	<!-- A traveller on the ridge. -->
	<g transform="translate(477 148)">
		<path
			d="M-13 17q6-3 9-3L0 2q2-3 9-2L5 3l2 9q6 1 9 4L5 18l2 6q7 4 8 14 1 13 12 22l-9-1 4 5-21-2-12 3 5-27-8-4 1-6 8 1 3-6-2-5Z"
		/>
		<path d="M-15 65l1-37-2-5 3-4 2 4-1 4-1 38zM-5 55h4l-2 14h-5l3-4zM6 58h4l2 11H7z" />
		<path fill="var(--horizon)" opacity=".65" d="M-4 14L0 2l-2 11 4 1zm2 12-2 14-5 21 4-25z" />
	</g>
	<use href="#grove" transform="translate(565 155) scale(1.2)" />
	<use href="#grove" transform="translate(525 194) scale(.75)" />
	<use href="#grove" transform="translate(184 189) scale(.8)" />
	<path
		d="M0 220l186 12 27 15 43 7 36 19 75 11 34-20 5-10 33-18-3-9 12-2 13-10 26-4 30 13 44 6 50-20 89-10v160H0Z"
	/>
	<path
		fill="var(--dusk)"
		opacity=".52"
		d="M461 215l26-4-21 6-13 9-17 1 12-2zm-22 21 15-6-11 14-17 3 12-7-32 14z"
	/>
</svg>

<style>
	svg {
		width: 62%;
		right: -2%;
		top: 50%;
		transform: translateY(-50%);
		mask-image:
			radial-gradient(ellipse 44% 49% at 56% 48%, black 40%, transparent),
			linear-gradient(black 60%, transparent 88%);
		mask-composite: intersect;
	}
	@media (width < 64rem) {
		svg {
			width: 40%;
			top: -2.5rem;
			transform: none;
		}
	}
	@media (width < 40rem) {
		svg {
			width: min(61%, 17rem);
			top: -0.5rem;
			right: -1rem;
		}
	}
</style>
