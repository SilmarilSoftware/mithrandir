import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { CollectionRow } from '#lib/outputs/collections.ts';
import CollectionResults from './CollectionResults.svelte';

const show: CollectionRow = {
	id: 'o1',
	title: 'Harbor Patrol',
	libraryId: 'tv',
	libraryTitle: 'TV Shows · Upstairs',
	mediaType: 'show',
	kind: 'collection',
	itemCount: 1,
	posters: null,
	lastSyncedAt: null,
	createdAt: '2026-11-29T10:00:00Z',
	plexUrl: 'https://app.plex.tv/desktop/',
	autoApply: true
};

describe('CollectionResults', () => {
	it('keeps links, library names and auto-add status when switching to rows', async () => {
		const outputs: CollectionRow[] = [
			show,
			{ ...show, id: 'o2', title: 'Sunday', kind: 'playlist', itemCount: 3, autoApply: false },
			{ ...show, id: 'o3', title: 'Classic TV', autoApply: false }
		];
		const { rerender } = render(CollectionResults, {
			outputs,
			showLibrary: true,
			list: false,
			sort: 'title',
			onsort: vi.fn()
		});
		const link = () => screen.getByRole('link', { name: show.title });
		expect(link()).toHaveAttribute('href', '/collections/o1');
		expect(link()).toHaveAccessibleDescription(/1 show · TV Shows · Upstairs/);
		await rerender({ list: true });
		expect(link()).toHaveAttribute('href', '/collections/o1');
		expect(link()).toHaveAccessibleDescription(/1 show · TV Shows · Upstairs/);
		const table = within(screen.getByRole('table', { name: 'Collections and playlists' }));
		const row = within(table.getByRole('row', { name: /Harbor Patrol/ }));
		expect(row.getByRole('cell', { name: 'TV Shows · Upstairs' })).toBeInTheDocument();
		expect(row.getByRole('cell', { name: '1 show' })).toBeInTheDocument();
		expect(row.getByText('On')).toBeInTheDocument();
		const playlist = within(table.getByRole('row', { name: /Sunday/ }));
		expect(playlist.getByRole('cell', { name: 'Playlist' })).toBeInTheDocument();
		expect(playlist.getByText('Not available for playlists')).toBeInTheDocument();
		const classic = within(table.getByRole('row', { name: /Classic TV/ }));
		expect(classic.getByText('Off')).toBeInTheDocument();
	});

	it('reflects the shared order and sends both sort directions to the toolbar', async () => {
		const onsort = vi.fn();
		const { rerender } = render(CollectionResults, {
			outputs: [show],
			list: true,
			sort: 'title',
			onsort
		});
		const title = screen.getByRole('columnheader', { name: 'Title' });
		const items = screen.getByRole('columnheader', { name: 'Items' });
		expect(title).toHaveAttribute('aria-sort', 'ascending');
		await fireEvent.click(within(title).getByRole('button'));
		expect(onsort).toHaveBeenLastCalledWith('title-desc');
		await rerender({ sort: 'title-desc' });
		expect(title).toHaveAttribute('aria-sort', 'descending');
		await fireEvent.click(within(items).getByRole('button'));
		expect(onsort).toHaveBeenLastCalledWith('most');
		await rerender({ sort: 'most' });
		expect(title).not.toHaveAttribute('aria-sort');
		expect(items).toHaveAttribute('aria-sort', 'descending');
		await fireEvent.click(within(items).getByRole('button'));
		expect(onsort).toHaveBeenLastCalledWith('fewest');
		await rerender({ sort: 'fewest' });
		expect(items).toHaveAttribute('aria-sort', 'ascending');
	});
});
