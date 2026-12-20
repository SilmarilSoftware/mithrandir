import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { toasts } from '../ui/toast.svelte';
import LibrarySwitches from './LibrarySwitches.svelte';

const lib = (id: string, title: string, enabled: boolean) => ({
	id,
	connectionId: 'c1',
	serverName: 'Basement',
	title,
	mediaType: 'movie',
	enabled,
	itemCount: 20,
	syncedAt: enabled ? '2026-11-25T18:00:00Z' : null,
	syncState: (enabled ? 'synced' : 'never') as 'synced' | 'never'
});

beforeEach(() => {
	toasts.length = 0;
});

describe('LibrarySwitches', () => {
	it('shows each library on or off and passes a change on', async () => {
		const onchange = vi.fn(async () => '');
		render(LibrarySwitches, {
			libraries: [lib('l1', 'Movies', true), lib('l2', 'Kids', false)],
			onchange
		});
		expect(screen.getByRole('listitem', { name: 'Movies' })).toHaveTextContent('20 movies');
		expect(screen.getByRole('listitem', { name: 'Kids' })).toHaveTextContent('Basement · off');
		const kids = screen.getByRole('switch', { name: 'Organize Kids' });
		expect(kids).toHaveAttribute('aria-checked', 'false');

		await fireEvent.click(kids);
		expect(onchange).toHaveBeenCalledWith('l2', true);

		await fireEvent.click(screen.getByRole('switch', { name: 'Organize Movies' }));
		expect(onchange).toHaveBeenLastCalledWith('l1', false);
		expect(toasts).toHaveLength(0);
	});

	it('counts a TV library in shows', () => {
		render(LibrarySwitches, {
			libraries: [{ ...lib('l3', 'TV Shows', true), mediaType: 'show', itemCount: 9 }],
			onchange: async () => ''
		});
		expect(screen.getByRole('listitem', { name: 'TV Shows' })).toHaveTextContent(
			'Basement · 9 shows'
		);
	});

	it('says why a change failed', async () => {
		render(LibrarySwitches, {
			libraries: [lib('l1', 'Movies', true)],
			onchange: async () => 'Plex did not answer'
		});
		await fireEvent.click(screen.getByRole('switch', { name: 'Organize Movies' }));
		await waitFor(() => expect(toasts.map((t) => t.message)).toEqual(['Plex did not answer']));
	});
});
