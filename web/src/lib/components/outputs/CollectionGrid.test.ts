import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import type { CollectionRow } from '#lib/outputs/collections.ts';
import { dropdownOptions, openDropdown, pickOption } from '#lib/testing/dropdown.ts';
import CollectionGrid from './CollectionGrid.svelte';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const row = (
	over: Partial<CollectionRow> & Pick<CollectionRow, 'id' | 'title'>
): CollectionRow => ({
	libraryId: 'movies',
	libraryTitle: 'Movies',
	mediaType: 'movie',
	kind: 'collection',
	itemCount: 3,
	posters: [
		{ id: 'i1', title: 'The Wrath of Khan' },
		{ id: 'i2', title: 'First Contact' }
	],
	lastSyncedAt: null,
	createdAt: '2026-11-29T10:00:00Z',
	plexUrl: 'https://app.plex.tv/desktop/',
	autoApply: false,
	...over
});

const outputs = [
	row({ id: 'o1', title: 'Star Trek', itemCount: 13, autoApply: true }),
	row({
		id: 'o2',
		title: 'Studio Ghibli',
		libraryId: 'anime',
		libraryTitle: 'Anime',
		itemCount: 22
	}),
	row({ id: 'o3', title: 'Rainy Sunday', kind: 'playlist', itemCount: 1 })
];
const library = (id: string, title: string, serverName = 'Basement', mediaType = 'movie') => ({
	id,
	title,
	serverName,
	mediaType,
	enabled: true,
	itemCount: 30,
	connectionId: 'c1',
	syncedAt: null,
	syncState: 'never' as const
});
const libraries = [library('movies', 'Movies'), library('anime', 'Anime')];

const grid = () => within(screen.getByRole('list', { name: 'Collections and playlists' }));
const cards = () =>
	grid()
		.getAllByRole('link')
		.map((a) => a.getAttribute('aria-label'));

describe('CollectionGrid', () => {
	it('shows a card per output across libraries, each opening it', () => {
		render(CollectionGrid, { outputs, libraries });
		expect(screen.getByText('2 collections and 1 playlist')).toBeInTheDocument();
		const trek = grid().getByRole('link', { name: 'Star Trek' });
		expect(trek).toHaveAttribute('href', '/collections/o1');
		expect(trek).toHaveAccessibleDescription(
			'Collection · 13 movies · Movies New movies that fit are added automatically.'
		);
		expect(within(trek).getByText('Auto-add on')).toBeInTheDocument();
		const rainy = grid().getByRole('link', { name: 'Rainy Sunday' });
		expect(rainy).toHaveAccessibleDescription('Playlist · 1 movie · Movies');
		expect(within(rainy).queryByText('Auto-add on')).not.toBeInTheDocument();
		// The cover is decoration: the card's name and description say it all.
		expect(
			within(trek).getByRole('img', {
				name: 'The Wrath of Khan, First Contact and 11 more',
				hidden: true
			})
		).toBeInTheDocument();
	});

	it('offers every library in one picker and shows only the picked library', async () => {
		render(CollectionGrid, { outputs, libraries, library: 'anime' });
		const picker = screen.getByRole('combobox', { name: 'Library' });
		expect(picker).toHaveTextContent('Anime');
		expect(await dropdownOptions(picker)).toEqual(['All libraries', 'Movies', 'Anime']);
		expect(screen.getByRole('button', { name: 'Browse media' })).toBeVisible();
		expect(cards()).toEqual(['Studio Ghibli']);
		// One library is showing, so the cards leave its name out.
		expect(grid().getByRole('link', { name: 'Studio Ghibli' })).toHaveAccessibleDescription(
			'Collection · 22 movies'
		);
		expect(screen.getByText('1 collection and 0 playlists')).toBeInTheDocument();
		await pickOption(picker, 'Movies');
		expect(goto).toHaveBeenLastCalledWith('/collections?library=movies', { reset: false });
		await pickOption(picker, 'All libraries');
		expect(goto).toHaveBeenLastCalledWith('/collections', { reset: false });
	});

	it('distinguishes duplicate titles by server even with dozens of libraries', async () => {
		const many = [
			library('movies', 'Movies', 'choicetv'),
			...Array.from({ length: 30 }, (_, i) => library(`lib${i}`, `Library ${i}`, 'choicetv')),
			library('anime', 'Movies', 'JVision')
		];
		const { rerender } = render(CollectionGrid, { outputs, libraries: many });
		const picker = screen.getByRole('combobox', { name: 'Library' });
		expect(picker).toHaveTextContent('All libraries');
		expect(screen.queryByRole('navigation', { name: 'Libraries' })).not.toBeInTheDocument();
		expect(grid().getByRole('link', { name: 'Star Trek' })).toHaveAccessibleDescription(
			/Movies · choicetv/
		);
		expect(grid().getByRole('link', { name: 'Studio Ghibli' })).toHaveAccessibleDescription(
			'Collection · 22 movies · Movies · JVision'
		);
		const list = within(await openDropdown(picker));
		expect(list.getAllByRole('option')).toHaveLength(33);
		const server = within(list.getByRole('group', { name: 'JVision' }));
		await fireEvent.pointerUp(server.getByRole('option', { name: 'Movies' }));
		expect(goto).toHaveBeenLastCalledWith('/collections?library=anime', { reset: false });
		await rerender({ library: 'anime' });
		expect(picker).toHaveTextContent('Movies · JVision');
		expect(cards()).toEqual(['Studio Ghibli']);
	});

	it('switches between collections, playlists and both', async () => {
		render(CollectionGrid, { outputs, libraries });
		const kinds = within(screen.getByRole('group', { name: 'Kind' }));
		expect(kinds.getByRole('button', { name: 'All 3' })).toHaveAttribute('aria-pressed', 'true');
		await fireEvent.click(kinds.getByRole('button', { name: 'Playlists 1' }));
		expect(kinds.getByRole('button', { name: 'Playlists 1' })).toHaveAttribute(
			'aria-pressed',
			'true'
		);
		expect(cards()).toEqual(['Rainy Sunday']);
		expect(screen.getByText('1 playlist')).toBeInTheDocument();
		await fireEvent.click(kinds.getByRole('button', { name: 'Collections 2' }));
		expect(cards()).toEqual(['Star Trek', 'Studio Ghibli']);
		expect(screen.getByText('2 collections')).toBeInTheDocument();
	});

	it('searches titles, and says when nothing matches', async () => {
		render(CollectionGrid, { outputs, libraries });
		const search = screen.getByRole('searchbox', { name: 'Search titles' });
		expect(search).toHaveAttribute('placeholder', 'Search titles');
		await fireEvent.input(search, { target: { value: 'star' } });
		expect(cards()).toEqual(['Star Trek']);
		await fireEvent.input(search, { target: { value: 'zzz' } });
		expect(
			screen.queryByRole('list', { name: 'Collections and playlists' })
		).not.toBeInTheDocument();
		expect(screen.getByText('Nothing matches')).toBeInTheDocument();
	});

	it('clears title, kind and library together when nothing matches', async () => {
		const { rerender } = render(CollectionGrid, { outputs, libraries, library: 'movies' });
		await fireEvent.click(screen.getByRole('button', { name: 'Playlists 1' }));
		await fireEvent.input(screen.getByRole('searchbox'), { target: { value: 'zzz' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
		expect(goto).toHaveBeenLastCalledWith('/collections', { reset: false });
		await rerender({ library: '' });
		expect(screen.getByRole('searchbox')).toHaveValue('');
		expect(screen.getByRole('button', { name: 'All 3' })).toHaveAttribute('aria-pressed', 'true');
		expect(cards()).toEqual(['Rainy Sunday', 'Star Trek', 'Studio Ghibli']);
	});

	it('matches search to the chosen kind and keeps creation in Chat', async () => {
		render(CollectionGrid, { outputs, libraries, library: 'movies' });
		for (const kind of ['playlist', 'collection']) {
			await fireEvent.click(screen.getByRole('button', { name: new RegExp(kind, 'i') }));
			expect(screen.getByRole('searchbox', { name: `Find a ${kind}` })).toHaveAttribute(
				'placeholder',
				`Find a ${kind}`
			);
			expect(screen.queryByRole('link', { name: /Ask/ })).not.toBeInTheDocument();
		}
	});

	it('keeps the title search and sort in both views, including header changes', async () => {
		render(CollectionGrid, { outputs, libraries });
		const sort = screen.getByRole('combobox', { name: 'Sort by' });
		expect(sort).toHaveTextContent('Title A–Z');
		expect(cards()).toEqual(['Rainy Sunday', 'Star Trek', 'Studio Ghibli']);
		await fireEvent.input(screen.getByRole('searchbox'), { target: { value: 'st' } });
		await pickOption(sort, 'Most items');
		expect(cards()).toEqual(['Studio Ghibli', 'Star Trek']);
		await fireEvent.click(screen.getByRole('button', { name: 'List view' }));
		const table = within(screen.getByRole('table', { name: 'Collections and playlists' }));
		expect(table.getAllByRole('link')[0]).toHaveAttribute('href', '/collections/o2');
		await fireEvent.click(table.getByRole('button', { name: 'Items' }));
		expect(sort).toHaveTextContent('Fewest items');
		await fireEvent.click(screen.getByRole('button', { name: 'Grid view' }));
		expect(cards()).toEqual(['Star Trek', 'Studio Ghibli']);
		expect(screen.getByRole('searchbox')).toHaveValue('st');
	});

	it('counts both sources and filters them by management and auto-add', async () => {
		const adoptable = [{ ...outputs[2], ratingKey: '1', title: 'Alien Night' }];
		render(CollectionGrid, { outputs, libraries, adoptable });
		const kinds = within(screen.getByRole('group', { name: 'Kind' }));
		expect(kinds.getByRole('button', { name: 'All 4' })).toBeVisible();
		expect(kinds.getByRole('button', { name: 'Playlists 2' })).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Filters' }));
		const source = screen.getByRole('combobox', { name: 'Source' });
		await pickOption(source, 'Managed');
		expect(kinds.getByRole('button', { name: 'All 3' })).toBeVisible();
		const auto = screen.getByRole('combobox', { name: 'Auto-add' });
		await pickOption(auto, 'On');
		expect(cards()).toEqual(['Star Trek']);
		await pickOption(auto, 'Off');
		expect(cards()).toEqual(['Studio Ghibli']);
		await pickOption(source, 'Made in Plex');
		expect(auto).toBeDisabled();
		expect(kinds.getByRole('button', { name: 'Collections 0' })).toBeVisible();
		expect(screen.getByRole('button', { name: 'Adopt Alien Night' })).toBeVisible();
		await fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }));
		expect(kinds.getByRole('button', { name: 'All 4' })).toBeVisible();
	});

	it('keeps managed results when Plex titles could not be loaded', () => {
		render(CollectionGrid, { outputs, libraries, plexUnavailable: true });
		expect(screen.getByRole('alert')).toHaveTextContent('Made in Plex');
		expect(cards()).toHaveLength(3);
	});

	it('searches managed and Plex titles together, including Plex-only matches', async () => {
		const adoptable = [{ ...outputs[2], ratingKey: '1', title: 'Alien Night' }];
		render(CollectionGrid, { outputs, libraries, adoptable });
		const search = screen.getByRole('searchbox');
		await fireEvent.input(search, { target: { value: 'star' } });
		expect(cards()).toEqual(['Star Trek']);
		expect(screen.queryByRole('list', { name: 'Made in Plex' })).not.toBeInTheDocument();
		await fireEvent.input(search, { target: { value: 'alien' } });
		expect(screen.getByText('1 made in Plex')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Adopt Alien Night' })).toBeVisible();
		expect(screen.queryByText('Nothing matches')).not.toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Collections 0' }));
		expect(screen.queryByRole('list', { name: 'Made in Plex' })).not.toBeInTheDocument();
		expect(screen.getByText('Nothing matches')).toBeVisible();
	});

	it('hides the library picker and names no library with only one library', () => {
		render(CollectionGrid, { outputs: [outputs[0], outputs[2]], libraries: libraries.slice(0, 1) });
		expect(screen.queryByRole('combobox', { name: 'Library' })).not.toBeInTheDocument();
		expect(screen.queryByRole('navigation', { name: 'Libraries' })).not.toBeInTheDocument();
		expect(grid().getByRole('link', { name: 'Rainy Sunday' })).toHaveAccessibleDescription(
			'Playlist · 1 movie'
		);
	});

	it('offers Browse media and counts shows in a TV library', () => {
		const tv = row({
			id: 'o4',
			title: 'Harbor Patrol',
			libraryId: 'tv',
			mediaType: 'show',
			itemCount: 2
		});
		render(CollectionGrid, {
			outputs: [tv],
			libraries: [...libraries, library('tv', 'TV Shows', 'Basement', 'show')],
			library: 'tv'
		});
		expect(screen.getByRole('button', { name: 'Browse media' })).toBeVisible();
		expect(grid().getByRole('link', { name: 'Harbor Patrol' })).toHaveAccessibleDescription(
			'Collection · 2 shows'
		);
	});

	it('points at Review and Browse media when nothing is in Plex yet', () => {
		render(CollectionGrid, { outputs: [], libraries });
		expect(screen.getByText('Nothing in Plex yet')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Review' })).toHaveAttribute('href', '/review');
		expect(screen.getByRole('button', { name: 'Browse media' })).toBeVisible();
		expect(screen.queryByRole('group', { name: 'Kind' })).not.toBeInTheDocument();
	});
});
