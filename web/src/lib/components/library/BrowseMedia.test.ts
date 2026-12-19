import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import BrowseMedia from './BrowseMedia.svelte';

const movie = {
	id: 'movies',
	title: 'Movies',
	connectionId: 'c1',
	serverName: 'Basement',
	mediaType: 'movie',
	enabled: true,
	itemCount: 21,
	syncedAt: null,
	syncState: 'never' as const
};

describe('BrowseMedia', () => {
	it('opens links grouped by server, including libraries with the same name', async () => {
		const other = { ...movie, id: 'other', connectionId: 'c2', serverName: 'Attic' };
		const tv = { ...movie, id: 'tv', title: 'TV Shows', mediaType: 'show', itemCount: 1 };
		render(BrowseMedia, { libraries: [movie, other, tv] });
		const trigger = screen.getByRole('button', { name: 'Browse media' });
		expect(trigger).toHaveAttribute('aria-expanded', 'false');
		expect(screen.queryByRole('link')).toBeNull();

		await fireEvent.click(trigger);
		expect(trigger).toHaveAttribute('aria-expanded', 'true');
		const basement = within(await screen.findByRole('list', { name: 'Basement' }));
		const attic = within(screen.getByRole('list', { name: 'Attic' }));
		const downstairs = basement.getByRole('link', { name: 'Movies' });
		const upstairs = attic.getByRole('link', { name: 'Movies' });
		expect(downstairs).toHaveAttribute('href', '/libraries/movies');
		expect(upstairs).toHaveAttribute('href', '/libraries/other');
		const shows = basement.getByRole('link', { name: 'TV Shows' });
		expect(shows).toHaveAttribute('href', '/libraries/tv');
		expect(shows).toHaveAccessibleDescription('1 show · Basement · not synced yet');
		expect(basement.getByText('1 show')).toBeVisible();
	});
});
