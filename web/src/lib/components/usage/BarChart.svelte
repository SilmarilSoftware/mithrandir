<script lang="ts">
	import { bucketDay, bucketName, count, niceMax, type Series } from './format.ts';

	// Columns of counts over time, one per bucket, stacked by series in the
	// chart colours (docs/ui.md). Hovering a column shows its values; the
	// same numbers are in a table under the chart. Plain SVG, no library.
	let {
		label,
		unit,
		buckets,
		bucketDays,
		series
	}: {
		/** What the chart counts, as its accessible name: "Chats started". */
		label: string;
		/** The plural noun the totals are in: "chats". */
		unit: string;
		buckets: string[];
		bucketDays: number;
		/** At most four, plus "Other" (foldSeries). */
		series: Series[];
	} = $props();

	const fills = ['fill-chart-1', 'fill-chart-2', 'fill-chart-3', 'fill-chart-4'];
	const swatches = ['bg-chart-1', 'bg-chart-2', 'bg-chart-3', 'bg-chart-4'];
	const colour = (s: Series, i: number, kind: 'fill' | 'swatch') =>
		s.name === 'Other'
			? kind === 'fill'
				? 'fill-chart-other'
				: 'bg-chart-other'
			: (kind === 'fill' ? fills : swatches)[i];

	const height = 168;
	const pad = { left: 44, top: 8, bottom: 24 };
	const plotH = height - pad.top - pad.bottom;
	// The gap between stacked segments, in the card's colour.
	const gap = 2;

	let measured = $state(0);
	let active = $state<number | null>(null);

	const width = $derived(measured || 600);
	const totals = $derived(
		buckets.map((_, i) => series.reduce((sum, s) => sum + (s.values[i] ?? 0), 0))
	);
	const total = $derived(totals.reduce((a, b) => a + b, 0));
	const scaleTop = $derived(niceMax(Math.max(0, ...totals)));
	const slot = $derived(buckets.length ? (width - pad.left) / buckets.length : 0);
	const barW = $derived(Math.max(2, Math.min(24, slot - gap * 2)));
	const y = (v: number) => pad.top + plotH - (v / scaleTop) * plotH;

	/** A column with its top corners rounded and its foot square on the baseline. */
	function column(x: number, top: number, w: number, h: number, round: boolean): string {
		const r = round ? Math.min(4, h, w / 2) : 0;
		return `M${x},${top + h}V${top + r}Q${x},${top} ${x + r},${top}H${x + w - r}Q${x + w},${top} ${x + w},${top + r}V${top + h}Z`;
	}

	/** Each bucket's segments, bottom up, with a gap above every one but the top. */
	const columns = $derived(
		buckets.map((_, i) => {
			const x = pad.left + slot * i + (slot - barW) / 2;
			const shown = series.map((s, n) => ({ n, v: s.values[i] ?? 0 })).filter((p) => p.v > 0);
			let base = 0;
			return shown.map((p, k) => {
				const bottom = y(base);
				base += p.v;
				const topY = y(base);
				const last = k === shown.length - 1;
				const h = Math.max(0, bottom - topY - (last ? 0 : gap));
				return { d: column(x, topY, barW, h, last), cls: colour(series[p.n], p.n, 'fill') };
			});
		})
	);
	const ticks = $derived([0, scaleTop / 2, scaleTop]);
	const labelled = $derived(
		[...new Set([0, Math.floor((buckets.length - 1) / 2), buckets.length - 1])].filter(
			(i) => i >= 0
		)
	);
	const tipLeft = $derived(
		active === null ? 0 : Math.min(Math.max(pad.left + slot * (active + 0.5), 80), width - 80)
	);
</script>

{#if total === 0}
	<p class="text-sm text-muted-fg">None in this period.</p>
{:else}
	<div class="flex flex-col gap-3">
		{#if series.length > 1}
			<ul class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted-fg" aria-label="{label} legend">
				{#each series as s, n (s.name)}
					<li class="flex items-center gap-1.5">
						<span class="size-2.5 rounded-sm {colour(s, n, 'swatch')}" aria-hidden="true"></span>
						{s.name}
					</li>
				{/each}
			</ul>
		{/if}
		<div class="relative" bind:clientWidth={measured}>
			<svg
				{width}
				{height}
				role="img"
				aria-label="{label}: {count(total)} {unit} from {bucketDay(buckets[0])} to {bucketDay(
					buckets[buckets.length - 1]
				)}"
				class="block overflow-visible"
				onpointerleave={() => (active = null)}
			>
				{#each ticks as t (t)}
					<line
						x1={pad.left}
						x2={width}
						y1={y(t)}
						y2={y(t)}
						class="stroke-border"
						stroke-width="1"
						shape-rendering="crispEdges"
					/>
					<text
						x={pad.left - 8}
						y={y(t)}
						dy="0.32em"
						text-anchor="end"
						class="fill-muted-fg text-[11px] tabular-nums"
					>
						{count(t)}
					</text>
				{/each}
				{#each columns as segments, i (i)}
					{#each segments as s, k (k)}
						<path d={s.d} class={s.cls} />
					{/each}
				{/each}
				{#each labelled as i (i)}
					<text
						x={pad.left + slot * (i + 0.5)}
						y={height - 6}
						text-anchor={i === 0 ? 'start' : i === buckets.length - 1 ? 'end' : 'middle'}
						dx={i === 0 ? -barW / 2 : i === buckets.length - 1 ? barW / 2 : 0}
						class="fill-muted-fg text-[11px]"
					>
						{bucketDay(buckets[i])}
					</text>
				{/each}
				{#each buckets as b, i (b)}
					<!-- One target per column, the plot's full height, for the tooltip. -->
					<rect
						x={pad.left + slot * i}
						y={pad.top}
						width={slot}
						height={plotH}
						fill="transparent"
						role="presentation"
						data-bucket={b}
						onpointerenter={() => (active = i)}
					/>
				{/each}
			</svg>
			{#if active !== null}
				<div
					class="pointer-events-none absolute top-0 z-10 min-w-36 -translate-x-1/2 rounded-md border bg-surface px-3 py-2 text-xs shadow-md"
					style:left="{tipLeft}px"
					role="status"
				>
					<p class="font-semibold">{bucketName(buckets[active], bucketDays)}</p>
					{#each series as s, n (s.name)}
						<p class="flex items-center gap-1.5">
							<span class="size-2 rounded-sm {colour(s, n, 'swatch')}" aria-hidden="true"></span>
							<span class="flex-1 whitespace-nowrap text-muted-fg">{s.name}</span>
							<span class="tabular-nums">{count(s.values[active] ?? 0)}</span>
						</p>
					{/each}
					{#if series.length > 1}
						<p class="mt-1 flex justify-between border-t pt-1">
							<span class="text-muted-fg">Total</span>
							<span class="tabular-nums">{count(totals[active])} {unit}</span>
						</p>
					{/if}
				</div>
			{/if}
		</div>
		<details class="text-sm">
			<summary class="cursor-pointer text-muted-fg hover:text-fg">Show as a table</summary>
			<div class="mt-2 max-h-72 overflow-auto">
				<table class="w-full text-left tabular-nums">
					<caption class="sr-only">{label}</caption>
					<thead class="text-muted-fg">
						<tr>
							<th class="py-1 pr-4 font-medium">{bucketDays > 1 ? 'Week of' : 'Day'}</th>
							{#each series as s (s.name)}<th class="py-1 pr-4 font-medium">{s.name}</th>{/each}
							{#if series.length > 1}<th class="py-1 font-medium">Total</th>{/if}
						</tr>
					</thead>
					<tbody>
						{#each buckets as b, i (b)}
							<tr class="border-t">
								<th class="py-1 pr-4 font-normal">{bucketDay(b)}</th>
								{#each series as s (s.name)}<td class="py-1 pr-4">
										{count(s.values[i] ?? 0)}
									</td>{/each}
								{#if series.length > 1}<td class="py-1">{count(totals[i])}</td>{/if}
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		</details>
	</div>
{/if}
