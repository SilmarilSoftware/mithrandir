// Numbers and dates as the usage page shows them.

const whole = new Intl.NumberFormat('en-US');
const short = new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 1 });

/** A count in full under 10,000 and compact above: 1,284, 12.9K, 4.2M. */
export function count(n: number): string {
	return Math.abs(n) < 10_000 ? whole.format(n) : short.format(n);
}

/** A size in bytes as KB, MB or GB. */
export function size(bytes: number): string {
	if (bytes >= 1e9) return `${(bytes / 1e9).toFixed(1)} GB`;
	if (bytes >= 1e6) return `${(bytes / 1e6).toFixed(1)} MB`;
	return `${Math.ceil(bytes / 1e3)} KB`;
}

/** A count and its noun: "1 library", "3 libraries". */
export function plural(n: number, one: string, many = one + 's'): string {
	return `${count(n)} ${n === 1 ? one : many}`;
}

const day = new Intl.DateTimeFormat('en-US', { month: 'short', day: 'numeric' });
const dayTime = new Intl.DateTimeFormat('en-US', {
	month: 'short',
	day: 'numeric',
	hour: 'numeric',
	minute: '2-digit'
});

/** A moment in the viewer's time zone: "Nov 23, 2:05 PM". */
export function when(at: string): string {
	return dayTime.format(new Date(at));
}

/** The day a bucket starts, in the viewer's time zone: "Nov 23". */
export function bucketDay(at: string): string {
	return day.format(new Date(at));
}

/** A bucket's name in a tooltip or table: "Nov 23", or "Week of Nov 17". */
export function bucketName(at: string, bucketDays: number): string {
	return bucketDays > 1 ? `Week of ${bucketDay(at)}` : bucketDay(at);
}

/**
 * The top of a chart's scale: the smallest 2, 4, 6, 8 or 10 times a power
 * of ten that holds max, so the ticks at zero, half and the top are whole.
 */
export function niceMax(max: number): number {
	if (max <= 2) return 2;
	const power = 10 ** (Math.floor(Math.log10(max)) - 1);
	const step = [2, 4, 6, 8, 10, 20, 40, 60, 80, 100].find((s) => s * power >= max) ?? 100;
	return Math.round(step * power);
}

/** A series for a chart: a name and a value per bucket. */
export type Series = { name: string; values: number[] };

/**
 * At most four series, the rest summed into "Other", so a chart never needs
 * a fifth colour. Series keep their order.
 */
export function foldSeries(series: Series[], keep = 4): Series[] {
	if (series.length <= keep) return series;
	const rest = series.slice(keep);
	const other = rest[0].values.map((_, i) => rest.reduce((sum, s) => sum + (s.values[i] ?? 0), 0));
	return [...series.slice(0, keep), { name: 'Other', values: other }];
}

/** A wait in milliseconds: "0.8 s", "12 s", "1 min 5 s". */
export function duration(ms: number): string {
	if (ms < 10_000) return `${(ms / 1000).toFixed(1)} s`;
	if (ms < 60_000) return `${Math.round(ms / 1000)} s`;
	const secs = Math.round(ms / 1000);
	return `${Math.floor(secs / 60)} min ${secs % 60} s`;
}

/** part as a whole percentage of whole, or "–" when whole is 0. */
export function percent(part: number, whole: number): string {
	return whole ? `${Math.round((100 * part) / whole)}%` : '–';
}
