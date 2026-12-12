import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import { fullTime } from '#lib/time.ts';
import RelativeTime from './RelativeTime.svelte';

describe('RelativeTime', () => {
	const now = () => new Date('2026-11-26T12:00:00Z');

	it('shows how long ago, with the full time on hover', () => {
		render(RelativeTime, { at: '2026-11-26T11:58:00Z', now });
		const time = screen.getByText('2 minutes ago');
		expect(time.tagName).toBe('TIME');
		expect(time).toHaveAttribute('datetime', '2026-11-26T11:58:00.000Z');
		expect(time).toHaveAttribute('title', fullTime('2026-11-26T11:58:00Z'));
	});

	it('follows the clock it is given', async () => {
		const { rerender } = render(RelativeTime, { at: '2026-11-26T11:58:00Z', now });
		await rerender({ at: '2026-11-26T11:58:00Z', now: () => new Date('2026-11-26T14:00:00Z') });
		expect(screen.getByText('2 hours ago')).toBeInTheDocument();
	});
});
