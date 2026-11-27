import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Adoptable } from '$lib/outputs/drift';
import { stubApi } from '$lib/testing/fetch';
import OutputAdopt from './OutputAdopt.svelte';

const post = 'POST /api/v1/libraries/l1/outputs';
const adoptable: Adoptable[] = [
	{
		kind: 'collection',
		ratingKey: '70',
		title: 'Westerns',
		itemCount: 2,
		posters: [
			{ id: 'i1', title: 'The General' },
			{ id: 'i2', title: 'Go West' }
		]
	},
	{ kind: 'playlist', ratingKey: '80', title: 'Friday', itemCount: 1, posters: [] }
];

afterEach(() => vi.unstubAllGlobals());

describe('OutputAdopt', () => {
	it('lists what was made in Plex and adopts one', async () => {
		const seen = stubApi({ [post]: { status: 201, body: { id: 'o1' } } });
		const onadopted = vi.fn();
		render(OutputAdopt, { libraryId: 'l1', adoptable, onadopted });
		const rows = within(screen.getByRole('list', { name: 'Made in Plex' }));
		expect(rows.getByRole('listitem', { name: 'Westerns' })).toHaveTextContent(
			'Collection · 2 films'
		);
		expect(rows.getByRole('listitem', { name: 'Friday' })).toHaveTextContent('Playlist · 1 film');

		await fireEvent.click(screen.getByRole('button', { name: 'Adopt Friday' }));
		await vi.waitFor(() => expect(onadopted).toHaveBeenCalledOnce());
		const sent = seen.find((r) => r.method === 'POST')!;
		expect(await sent.json()).toEqual({ kind: 'playlist', ratingKey: '80' });
	});

	it('says why an adoption was refused', async () => {
		stubApi({
			[post]: {
				status: 422,
				body: { status: 422, detail: 'Plex holds something in this playlist that is not a film' }
			}
		});
		const onadopted = vi.fn();
		render(OutputAdopt, { libraryId: 'l1', adoptable, onadopted });
		await fireEvent.click(screen.getByRole('button', { name: 'Adopt Friday' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('not a film');
		expect(onadopted).not.toHaveBeenCalled();
		expect(screen.getByRole('button', { name: 'Adopt Friday' })).toBeEnabled();
	});

	it('shows nothing when there is nothing to adopt', () => {
		render(OutputAdopt, { libraryId: 'l1', adoptable: [] });
		expect(screen.queryByRole('list', { name: 'Made in Plex' })).not.toBeInTheDocument();
	});
});
