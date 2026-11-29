import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import type { OutputSummary } from '$lib/outputs/drift';
import OutputList from './OutputList.svelte';

const now = () => new Date('2026-11-27T12:00:00Z');
const summary = (over: Partial<OutputSummary> = {}): OutputSummary => ({
	id: 'o1',
	libraryId: 'l1',
	kind: 'collection',
	title: 'Keaton at His Best',
	itemCount: 2,
	posters: [
		{ id: 'i1', title: 'Sherlock Jr.' },
		{ id: 'i2', title: 'The General' }
	],
	lastSyncedAt: '2026-11-27T11:58:00Z',
	createdAt: '2026-11-27T11:58:00Z',
	plexUrl: 'https://app.plex.tv/desktop/#!/server/m/details?key=%2Flibrary%2Fmetadata%2F9',
	autoApply: false,
	...over
});

describe('OutputList', () => {
	it('links each collection and playlist to its page with its kind, size and age', () => {
		render(OutputList, {
			outputs: [summary(), summary({ id: 'o2', kind: 'playlist', title: 'Friday', itemCount: 1 })],
			now
		});
		const rows = within(screen.getByRole('list', { name: 'Collections and playlists' }));
		const keaton = rows.getByRole('link', { name: 'Keaton at His Best' });
		expect(keaton).toHaveAttribute('href', '/libraries/l1/outputs/o1');
		expect(keaton).toHaveAccessibleDescription('Collection · 2 films · added 2 minutes ago');
		expect(rows.getByRole('link', { name: 'Friday' })).toHaveAccessibleDescription(
			'Playlist · 1 film · added 2 minutes ago'
		);
	});

	it('marks a collection whose auto-apply rule is on', () => {
		render(OutputList, {
			outputs: [summary({ autoApply: true }), summary({ id: 'o2', title: 'Westerns' })],
			now
		});
		const rows = within(screen.getByRole('list', { name: 'Collections and playlists' }));
		const keaton = within(rows.getByRole('listitem', { name: 'Keaton at His Best' }));
		expect(keaton.getByTitle('New films that fit are added automatically')).toHaveTextContent(
			'Auto'
		);
		expect(keaton.getByRole('link')).toHaveAccessibleDescription(
			'Collection · 2 films · added 2 minutes ago New films that fit are added automatically.'
		);
		expect(
			within(rows.getByRole('listitem', { name: 'Westerns' })).queryByText('Auto')
		).not.toBeInTheDocument();
	});

	it('says where outputs come from when there are none', () => {
		render(OutputList, { outputs: [], now });
		expect(screen.getByText('Nothing in Plex yet')).toBeInTheDocument();
		expect(screen.getByText(/add to Plex from Review appear here/)).toBeInTheDocument();
	});
});
