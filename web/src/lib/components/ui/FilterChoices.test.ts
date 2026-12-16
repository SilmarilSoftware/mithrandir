import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import FilterChoices from './FilterChoices.svelte';

describe('FilterChoices', () => {
	it('marks the current choice, includes zero counts and reports a change', async () => {
		const onpick = vi.fn();
		render(FilterChoices, {
			label: 'Show',
			options: [
				{ label: 'Waiting', value: 'waiting', count: 0 },
				{ label: 'In Plex', value: 'in_plex', count: 15 }
			],
			value: 'in_plex',
			onpick
		});
		const filters = within(screen.getByRole('group', { name: 'Show' }));
		const waiting = filters.getByRole('button', { name: 'Waiting 0' });
		expect(waiting).toHaveAttribute('aria-pressed', 'false');
		expect(filters.getByRole('button', { name: 'In Plex 15' })).toHaveAttribute(
			'aria-pressed',
			'true'
		);
		await fireEvent.click(waiting);
		expect(onpick).toHaveBeenCalledExactlyOnceWith('waiting');
	});
});
