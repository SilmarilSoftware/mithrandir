import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import type { OutputDetail } from '#lib/outputs/drift.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import OutputView from './OutputView.svelte';

const now = () => new Date('2026-11-27T12:00:00Z');
const film = (id: string, title: string) => ({ id, title, year: 1924 });
const detail = (over: Partial<OutputDetail> = {}): OutputDetail => ({
	id: 'o1',
	libraryId: 'l1',
	libraryTitle: 'Movies',
	mediaType: 'movie',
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
	it('shows the hero, the movies as posters and that Plex matches', () => {
		render(OutputView, { output: detail(), now });
		expect(screen.getByRole('heading', { name: 'Keaton at His Best' })).toBeInTheDocument();
		expect(screen.getByText('Collection · Movies')).toBeInTheDocument();
		const hero = within(screen.getByRole('region', { name: 'Keaton at His Best' }));
		expect(hero.getByText(/^2 movies/).closest('p')).toHaveTextContent(
			/2 movies · added to Plex 10 minutes ago · in step with Plex/
		);
		expect(screen.getByText('in step with Plex')).toHaveAttribute(
			'title',
			'Plex holds exactly the movies Mithrandir added.'
		);
		expect(screen.getByRole('link', { name: 'Open in Plex' })).toHaveAttribute(
			'href',
			detail().plexUrl
		);
		expect(screen.getByRole('heading', { name: 'Movies' })).toBeInTheDocument();
		const titles = within(screen.getByRole('list', { name: 'Titles' }));
		expect(titles.getAllByRole('listitem')).toHaveLength(2);
		expect(titles.getByRole('link', { name: /Sherlock Jr\./ })).toHaveAttribute(
			'href',
			'/libraries/l1/items/i1'
		);
		expect(
			screen.getByRole('switch', { name: 'Add new movies that fit automatically' })
		).toBeInTheDocument();
		// Nothing to explain while Plex matches.
		expect(screen.queryByRole('region', { name: 'Compared with Plex' })).not.toBeInTheDocument();
	});

	it('speaks of shows in a TV library and offers chat about it', () => {
		const show = (id: string, title: string) => ({ id, title, year: 1990 });
		render(OutputView, {
			output: detail({
				libraryTitle: 'TV Shows',
				mediaType: 'show',
				title: 'Harbor Patrol',
				items: [show('s1', 'Harbor Patrol'), show('s2', 'Harbor Patrol: Night Shift')],
				drift: {
					status: 'drifted',
					checkedAt: '2026-11-27T11:55:00Z',
					inPlexOnly: [],
					notInPlex: [show('s2', 'Harbor Patrol: Night Shift')]
				}
			}),
			now
		});
		const hero = within(screen.getByRole('region', { name: 'Harbor Patrol' }));
		expect(hero.getByText(/^2 shows/)).toBeInTheDocument();
		expect(hero.getByRole('button', { name: 'Chat about it' })).toBeEnabled();
		expect(screen.getByRole('heading', { name: 'Shows' })).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Add or remove shows' })).toBeInTheDocument();
		expect(screen.getByRole('region', { name: 'Compared with Plex' })).toHaveTextContent(
			/put Mithrandir's shows back\./
		);
		expect(
			screen.getByRole('switch', { name: 'Add new shows that fit automatically' })
		).toBeInTheDocument();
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
		expect(screen.getByText('changed in Plex')).toBeInTheDocument();
		const compared = within(screen.getByRole('region', { name: 'Compared with Plex' }));
		expect(
			compared.getByText('Someone changed this collection in Plex since Mithrandir added it.')
		).toBeInTheDocument();
		expect(screen.getByRole('region', { name: 'Compared with Plex' })).toHaveTextContent(
			/Plex last read 5 minutes ago\. Keep the changes made in Plex, or put Mithrandir's movies back\./
		);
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

	it('offers both directions when Plex changed', async () => {
		const seen = stubApi({});
		render(OutputView, {
			output: detail({
				drift: {
					status: 'drifted',
					checkedAt: '2026-11-27T11:55:00Z',
					inPlexOnly: [film('i3', 'Seven Chances')],
					notInPlex: []
				}
			}),
			now
		});
		const compared = within(screen.getByRole('region', { name: 'Compared with Plex' }));
		await fireEvent.click(compared.getByRole('button', { name: 'Sync to Plex…' }));
		const dialog = within(await screen.findByRole('dialog'));
		expect(
			dialog.getByText(
				'As of the last sync, this takes out 1 movie added in Plex. Movies stay in your library.'
			)
		).toBeInTheDocument();
		expect(seen).toHaveLength(0);
		expect(compared.getByRole('button', { name: 'Sync from Plex' })).toBeInTheDocument();
	});

	it('says when Plex no longer has it', () => {
		render(OutputView, {
			output: detail({
				drift: {
					status: 'missing',
					checkedAt: '2026-11-27T11:55:00Z',
					inPlexOnly: [],
					notInPlex: []
				}
			}),
			now
		});
		expect(screen.getByText('missing from Plex')).toBeInTheDocument();
		expect(
			within(screen.getByRole('region', { name: 'Compared with Plex' })).getByText(
				'The last sync did not find this collection in Plex.'
			)
		).toBeInTheDocument();
		// Neither direction can work on a collection Plex no longer has.
		expect(screen.queryByRole('button', { name: 'Sync from Plex' })).not.toBeInTheDocument();
	});

	it('says a playlist is not checked yet, as a collection', () => {
		render(OutputView, {
			output: detail({
				kind: 'playlist',
				drift: { status: 'unknown', checkedAt: null, inPlexOnly: [], notInPlex: [] }
			}),
			now
		});
		expect(screen.getByText('Playlist · Movies')).toBeInTheDocument();
		expect(screen.getByText('not checked yet')).toHaveAttribute(
			'title',
			'Not compared with Plex yet. The next sync checks it.'
		);
		expect(screen.queryByText(/Plex last read/)).not.toBeInTheDocument();
		expect(screen.queryByRole('switch')).not.toBeInTheDocument();
	});
});
