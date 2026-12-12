import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi, type Reply } from '#lib/testing/fetch.ts';
import ItemSearch from './ItemSearch.svelte';

const route = 'GET /api/v1/libraries/l1/items';
const film = (id: string, title: string, year = 1979) => ({ id, title, year });
const page = (...items: ReturnType<typeof film>[]): Reply => ({
	status: 200,
	body: { items, total: items.length, offset: 0, limit: 10 }
});

afterEach(() => vi.unstubAllGlobals());

function setup(exclude: string[] = []) {
	const onadd = vi.fn();
	render(ItemSearch, { libraryId: 'l1', exclude, delay: 0, onadd });
	const box = screen.getByRole('combobox', { name: 'Search the library' });
	const type = (value: string) => fireEvent.input(box, { target: { value } });
	return { onadd, box, type };
}

const options = () =>
	within(screen.getByRole('listbox', { name: 'Search results' })).queryAllByRole('option');

describe('ItemSearch', () => {
	it('shows results as you type, with films already added marked and disabled', async () => {
		const seen = stubApi({ [route]: page(film('i1', 'Alien'), film('i2', 'Aliens', 1986)) });
		const { box, type } = setup(['i1']);
		expect(screen.queryByRole('button', { name: 'Search' })).not.toBeInTheDocument();
		expect(box).toHaveAttribute('aria-expanded', 'false');

		await type('ali');
		await vi.waitFor(() => expect(options()).toHaveLength(2));
		expect(new URL(seen[0].url).searchParams.get('q')).toBe('ali');
		expect(box).toHaveAttribute('aria-expanded', 'true');
		const [alien, aliens] = options();
		expect(alien).toHaveTextContent('Added');
		expect(alien).toHaveAttribute('aria-disabled', 'true');
		expect(aliens).toHaveAttribute('aria-disabled', 'false');
		// The first film that can be added is highlighted.
		expect(aliens).toHaveAttribute('aria-selected', 'true');
		expect(box).toHaveAttribute('aria-activedescendant', aliens.id);
	});

	it('ignores a reply that arrives after a newer search', async () => {
		let releaseFirst: (r: Reply) => void = () => {};
		const first = new Promise<Reply>((resolve) => (releaseFirst = resolve));
		stubApi({
			[route]: (request) =>
				new URL(request.url).searchParams.get('q') === 'a' ? first : page(film('i2', 'Aliens'))
		});
		const { type } = setup();
		await type('a');
		await type('al');
		await vi.waitFor(() => expect(options()).toHaveLength(1));
		releaseFirst(page(film('i9', 'Amélie', 2001)));
		await new Promise((r) => setTimeout(r, 0));
		expect(options()).toHaveLength(1);
		expect(options()[0]).toHaveTextContent('Aliens');
	});

	it('moves with the arrow keys, skipping added films, and adds with Enter', async () => {
		stubApi({
			[route]: page(film('i1', 'Alien'), film('i2', 'Aliens'), film('i3', 'Alien 3'))
		});
		const { box, onadd, type } = setup(['i1']);
		await type('alien');
		await vi.waitFor(() => expect(options()).toHaveLength(3));
		await fireEvent.keyDown(box, { key: 'ArrowDown' });
		expect(options()[2]).toHaveAttribute('aria-selected', 'true');
		await fireEvent.keyDown(box, { key: 'ArrowDown' });
		expect(options()[2]).toHaveAttribute('aria-selected', 'true');
		await fireEvent.keyDown(box, { key: 'ArrowUp' });
		await fireEvent.keyDown(box, { key: 'ArrowUp' });
		expect(options()[1]).toHaveAttribute('aria-selected', 'true');
		await fireEvent.keyDown(box, { key: 'Enter' });
		expect(onadd).toHaveBeenCalledExactlyOnceWith(film('i2', 'Aliens'));
	});

	it('adds a film on click but not one already added', async () => {
		stubApi({ [route]: page(film('i1', 'Alien'), film('i2', 'Aliens')) });
		const { onadd, type } = setup(['i1']);
		await type('alien');
		await vi.waitFor(() => expect(options()).toHaveLength(2));
		await fireEvent.click(options()[0]);
		expect(onadd).not.toHaveBeenCalled();
		await fireEvent.click(options()[1]);
		expect(onadd).toHaveBeenCalledExactlyOnceWith(film('i2', 'Aliens'));
	});

	it('says when nothing matches and clears when the box is emptied', async () => {
		stubApi({ [route]: page() });
		const { type } = setup();
		await type('zzz');
		expect(await screen.findByText('No titles match.')).toBeInTheDocument();
		await type('');
		expect(screen.queryByText('No titles match.')).not.toBeInTheDocument();
	});
});
