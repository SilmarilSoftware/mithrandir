import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import LibraryList from './LibraryList.svelte';

const now = () => new Date('2026-11-28T12:00:00Z');
const lib = (id: string, title: string, rest: Record<string, unknown> = {}) => ({
	id,
	title,
	connectionId: 'c1',
	serverName: 'Basement',
	mediaType: 'movie',
	enabled: true,
	itemCount: 21,
	syncedAt: '2026-11-28T10:00:00Z',
	syncState: 'synced' as const,
	...rest
});

describe('LibraryList', () => {
	it('links each library to its page with its size, server and last sync', () => {
		render(LibraryList, {
			libraries: [lib('l1', 'Movies'), lib('l2', 'Anime', { itemCount: 1, syncedAt: null })],
			now
		});
		const list = screen.getByRole('list', { name: 'Libraries' });
		expect(list.querySelectorAll('li')).toHaveLength(2);
		const movies = screen.getByRole('link', { name: 'Movies' });
		expect(movies).toHaveAttribute('href', '/libraries/l1');
		expect(movies).toHaveAccessibleDescription('21 movies · Basement · synced 2 hours ago');
		expect(screen.getByRole('link', { name: 'Anime' })).toHaveAccessibleDescription(
			'1 movie · Basement · not synced yet'
		);
	});

	it('points to connecting a server when there is no library', () => {
		render(LibraryList, { libraries: [], now });
		expect(screen.getByText('No libraries yet')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Connect a Plex server' })).toHaveAttribute(
			'href',
			'/settings/servers'
		);
	});
});
