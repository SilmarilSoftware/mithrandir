import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import type { OutputDetail } from '$lib/outputs/drift';
import OutputView from './OutputView.svelte';

const now = () => new Date('2026-11-27T12:00:00Z');
const film = (id: string, title: string) => ({ id, title, year: 1924 });
const detail = (over: Partial<OutputDetail> = {}): OutputDetail => ({
	id: 'o1',
	libraryId: 'l1',
	kind: 'collection',
	title: 'Keaton at His Best',
	itemCount: 2,
	posters: [],
	items: [film('i1', 'Sherlock Jr.'), film('i2', 'The General')],
	lastSyncedAt: '2026-11-27T11:50:00Z',
	createdAt: '2026-11-27T11:50:00Z',
	plexUrl: 'https://app.plex.tv/desktop/#!/server/m/details?key=%2Flibrary%2Fmetadata%2F9',
	proposalId: 'p1',
	autoApply: false,
	autoApplySetAt: null,
	drift: { status: 'in_sync', checkedAt: '2026-11-27T11:55:00Z', inPlexOnly: [], notInPlex: [] },
	...over
});

describe('OutputView', () => {
	it('shows the films as posters, an Open in Plex link and that Plex matches', () => {
		render(OutputView, { output: detail(), now });
		expect(screen.getByRole('heading', { name: 'Keaton at His Best' })).toBeInTheDocument();
		expect(screen.getByText('Collection · 2 films')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Open in Plex' })).toHaveAttribute(
			'href',
			detail().plexUrl
		);
		const titles = within(screen.getByRole('list', { name: 'Titles' }));
		expect(titles.getAllByRole('listitem')).toHaveLength(2);
		expect(titles.getByRole('link', { name: /Sherlock Jr\./ })).toHaveAttribute(
			'href',
			'/libraries/l1/items/i1'
		);
		expect(
			screen.getByRole('switch', { name: 'Add new films that fit automatically' })
		).toBeInTheDocument();
		const compared = within(screen.getByRole('region', { name: 'Compared with Plex' }));
		expect(compared.getByText('In sync')).toBeInTheDocument();
		expect(
			compared.getByText('Plex holds exactly the films Mithrandir added.')
		).toBeInTheDocument();
		expect(screen.getByRole('region', { name: 'Compared with Plex' })).toHaveTextContent(
			/Added to Plex 10 minutes ago\.\s*Plex last read 5 minutes ago\./
		);
	});

	it('lists what Plex gained and lost when it drifted', () => {
		render(OutputView, {
			output: detail({
				drift: {
					status: 'drifted',
					checkedAt: '2026-11-27T11:55:00Z',
					inPlexOnly: [film('i3', 'Seven Chances')],
					notInPlex: [film('i2', 'The General')]
				}
			}),
			now
		});
		const compared = within(screen.getByRole('region', { name: 'Compared with Plex' }));
		expect(compared.getByText('Changed in Plex')).toBeInTheDocument();
		expect(
			within(compared.getByRole('list', { name: 'In Plex only' })).getByRole('listitem', {
				name: 'Seven Chances'
			})
		).toBeInTheDocument();
		expect(
			within(compared.getByRole('list', { name: 'Not in Plex' })).getByRole('listitem', {
				name: 'The General'
			})
		).toBeInTheDocument();
	});

	it('says a playlist is not compared yet', () => {
		render(OutputView, {
			output: detail({
				kind: 'playlist',
				drift: { status: 'unknown', checkedAt: null, inPlexOnly: [], notInPlex: [] }
			}),
			now
		});
		expect(screen.getByText('Playlist · 2 films')).toBeInTheDocument();
		expect(screen.getByText('Not checked')).toBeInTheDocument();
		expect(
			screen.getByText('Mithrandir does not compare playlists with Plex yet.')
		).toBeInTheDocument();
		expect(screen.queryByText(/Plex last read/)).not.toBeInTheDocument();
	});
});
