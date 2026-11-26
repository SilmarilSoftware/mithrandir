// Times shown in the app read as "2 minutes ago", with the full time on
// hover. The clock is always passed in, so tests never depend on wall time.

const relative = new Intl.RelativeTimeFormat('en', { numeric: 'auto' });

const steps: [Intl.RelativeTimeFormatUnit, number][] = [
	['minute', 60],
	['hour', 60 * 60],
	['day', 24 * 60 * 60],
	['month', 30 * 24 * 60 * 60],
	['year', 365 * 24 * 60 * 60]
];

function parse(at: Date | string): Date | undefined {
	if (at === '') return undefined;
	const d = typeof at === 'string' ? new Date(at) : at;
	return Number.isNaN(d.getTime()) ? undefined : d;
}

/** How long before (or after) `now` the time `at` is: "2 minutes ago", "yesterday". */
export function relativeTime(at: Date | string, now: Date): string {
	const d = parse(at);
	if (!d) return '';
	const seconds = (d.getTime() - now.getTime()) / 1000;
	if (Math.abs(seconds) < 60) return 'just now';
	let [unit, size] = steps[0];
	for (const step of steps) {
		if (Math.abs(seconds) < step[1]) break;
		[unit, size] = step;
	}
	return relative.format(Math.trunc(seconds / size), unit);
}

/** The full date and time, for a hover title: "Nov 26, 2026, 11:58 AM". */
export function fullTime(at: Date | string, timeZone?: string): string {
	const d = parse(at);
	if (!d) return '';
	return new Intl.DateTimeFormat('en-US', {
		dateStyle: 'medium',
		timeStyle: 'short',
		timeZone
	}).format(d);
}
