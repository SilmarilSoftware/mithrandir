import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import type { HomeLibrary } from '$lib/home/home';
import LibraryCard from './LibraryCard.svelte';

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

function show(lib: HomeLibrary) {
	render(LibraryCard, { lib, admin: true, now, onchanged: () => {} });
}

describe('LibraryCard', () => {
	it('shows when the schedule syncs next and that the last sync was automatic', () => {
		show({ ...movies, syncedAutomatically: true, nextSyncAt: '2026-11-29T16:00:00Z' });
		expect(screen.getByText('Synced automatically')).toBeInTheDocument();
		expect(screen.getByText('Next sync in 4 hours')).toBeInTheDocument();
	});

	it('shows no next sync when the schedule is off', () => {
		show(movies);
		expect(screen.getByText('Synced')).toBeInTheDocument();
		expect(screen.queryByText(/Next sync/)).not.toBeInTheDocument();
	});

	it('shows a scheduled sync in flight instead of the next one', () => {
		show({
			...movies,
			nextSyncAt: '2026-11-29T11:59:00Z',
			syncState: 'syncing',
			jobs: [
				{
					id: 'j1',
					type: 'plex.sync',
					status: 'running',
					attempts: 1,
					progressDone: 3,
					progressTotal: 21,
					trigger: 'schedule'
				}
			]
		});
		expect(screen.getAllByText('Syncing automatically · 3 of 21').length).toBeGreaterThan(0);
		expect(screen.queryByText(/Next sync/)).not.toBeInTheDocument();
	});

	it('says a library was never auto-categorized, and offers to run it', () => {
		show(movies);
		expect(screen.getByText('Not auto-categorized yet')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Auto-categorize' })).toBeEnabled();
	});
});
