import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import type { HomeLibrary } from '#lib/home/home.ts';
import LibraryTable from './LibraryTable.svelte';

const now = () => new Date('2026-11-29T12:00:00Z');

const movies: HomeLibrary = {
	id: 'l1',
	connectionId: 'c1',
	serverName: 'Basement',
	title: 'Movies',
	mediaType: 'movie',
	enabled: true,
	itemCount: 21,
	syncedAt: '2026-11-29T10:00:00Z',
	syncState: 'synced',
	index: { state: 'ready', itemsEmbedded: 21, itemsTotal: 21 },
	jobs: [],
	stagedProposals: 0
};

const show = (libs: HomeLibrary[]) =>
	render(LibraryTable, { libs, admin: true, now, onchanged: () => {} });

describe('LibraryTable', () => {
	it('words a library that was never synced or auto-categorized', () => {
		show([
			{ ...movies, syncedAt: null, index: { state: 'none', itemsEmbedded: 0, itemsTotal: 0 } }
		]);
		const row = within(screen.getByRole('article', { name: 'Movies' }));
		expect(row.getByText('Never')).toBeInTheDocument();
		expect(row.getByText('Not yet', { selector: 'span.text-muted-fg' })).toBeInTheDocument();
		expect(row.getByText('None')).toBeInTheDocument();
		expect(screen.getByText('Not synced yet')).toBeInTheDocument();
	});

	it('marks a failed index and a failed auto-categorize', () => {
		show([
			{
				...movies,
				index: { state: 'failed', itemsEmbedded: 3, itemsTotal: 21 },
				lastCategorize: { jobId: 'j0', status: 'failed', finishedAt: '2026-11-29T11:00:00Z' }
			}
		]);
		const row = within(screen.getByRole('article', { name: 'Movies' }));
		expect(row.getAllByText('Failed')).toHaveLength(2);
	});

	it('shows a library’s own index job in its row, not its server’s sync', () => {
		const job = (id: string, type: string) => ({
			id,
			type,
			status: 'running' as const,
			attempts: 1,
			progressDone: 5,
			progressTotal: 21
		});
		show([{ ...movies, jobs: [job('s', 'plex.sync'), job('i', 'index.library')] }]);
		const row = within(screen.getByRole('article', { name: 'Movies' }));
		expect(row.getByRole('status')).toHaveTextContent('Getting films ready for chat · 5 of 21');
		expect(screen.getByRole('status', { name: 'Sync of Basement' })).toHaveTextContent(
			'Syncing · 5 of 21'
		);
	});

	it('counts a TV library in shows and offers it no chat', () => {
		const tv: HomeLibrary = {
			...movies,
			id: 'l2',
			title: 'TV Shows',
			mediaType: 'show',
			itemCount: 1,
			index: { state: 'none', itemsEmbedded: 0, itemsTotal: 0 }
		};
		const { container } = show([movies, tv]);
		const row = within(screen.getByRole('article', { name: 'TV Shows' }));
		expect(row.getByText('No chat yet')).toBeInTheDocument();
		expect(row.getByText('1 show · not auto-categorized yet')).toBeInTheDocument();
		expect(row.queryByRole('link', { name: 'Chat' })).not.toBeInTheDocument();
		const films = within(screen.getByRole('article', { name: 'Movies' }));
		expect(films.getByRole('link', { name: 'Chat' })).toBeInTheDocument();
		expect(container.querySelector('[aria-hidden="true"].libraries-grid')).toHaveTextContent(
			/Library\s*Titles/
		);
	});

	it('opens the libraries that are off when none is on', () => {
		show([{ ...movies, enabled: false }]);
		expect(screen.getByRole('button', { name: /Not organised · 1/ })).toHaveAttribute(
			'aria-expanded',
			'true'
		);
		expect(screen.getByRole('switch', { name: 'Organise Movies' })).toBeInTheDocument();
		expect(screen.queryByRole('region')).not.toBeInTheDocument();
	});
});
