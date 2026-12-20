import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { AdoptableRow } from '#lib/outputs/collections.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import OutputAdopt from './OutputAdopt.svelte';

const post = 'POST /api/v1/libraries/l2/outputs';
const adoptable: AdoptableRow[] = [
	{
		libraryId: 'l1',
		libraryTitle: 'Movies',
		mediaType: 'movie',
		kind: 'collection',
		ratingKey: '70',
		title: 'Westerns',
		itemCount: 2,
		posters: [
			{ id: 'i1', title: 'The General' },
			{ id: 'i2', title: 'Go West' }
		]
	},
	{
		libraryId: 'l2',
		libraryTitle: 'Anime',
		mediaType: 'movie',
		kind: 'playlist',
		ratingKey: '80',
		title: 'Friday',
		itemCount: 1,
		posters: []
	}
];

afterEach(() => vi.unstubAllGlobals());

describe('OutputAdopt', () => {
	it('lists what was made in Plex in any library and adopts one in its library', async () => {
		const seen = stubApi({ [post]: { status: 201, body: { id: 'o1' } } });
		const onadopted = vi.fn();
		render(OutputAdopt, { adoptable, showLibrary: true, onadopted });
		const rows = within(screen.getByRole('list', { name: 'Made in Plex' }));
		expect(rows.getByRole('listitem', { name: 'Westerns' })).toHaveTextContent(
			'Collection · 2 movies · Movies'
		);
		expect(rows.getByRole('listitem', { name: 'Friday' })).toHaveTextContent(
			'Playlist · 1 movie · Anime'
		);

		await fireEvent.click(screen.getByRole('button', { name: 'Adopt Friday' }));
		await vi.waitFor(() => expect(onadopted).toHaveBeenCalledOnce());
		const sent = seen.find((r) => r.method === 'POST')!;
		expect(await sent.json()).toEqual({ kind: 'playlist', ratingKey: '80' });
	});

	it('keeps the same adoption targets and TV counts in list view', () => {
		const tv = { ...adoptable[1], mediaType: 'show' };
		render(OutputAdopt, { adoptable: [tv], list: true });
		const row = screen.getByRole('listitem', { name: 'Friday' });
		expect(row).toHaveTextContent('Playlist · 1 show');
		expect(within(row).getByRole('button', { name: 'Adopt Friday' })).toBeEnabled();
	});

	it('says why an adoption was refused', async () => {
		stubApi({
			[post]: {
				status: 422,
				body: { status: 422, detail: 'Plex holds something in this playlist that is not a movie' }
			}
		});
		const onadopted = vi.fn();
		render(OutputAdopt, { adoptable, onadopted });
		expect(screen.getByRole('listitem', { name: 'Friday' })).not.toHaveTextContent('Anime');
		await fireEvent.click(screen.getByRole('button', { name: 'Adopt Friday' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('not a movie');
		expect(onadopted).not.toHaveBeenCalled();
		expect(screen.getByRole('button', { name: 'Adopt Friday' })).toBeEnabled();
	});

	it('shows nothing when there is nothing to adopt', () => {
		render(OutputAdopt, { adoptable: [] });
		expect(screen.queryByRole('list', { name: 'Made in Plex' })).not.toBeInTheDocument();
	});
});
