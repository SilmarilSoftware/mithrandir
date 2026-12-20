import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi, type Reply } from '#lib/testing/fetch.ts';
import ProposalView from './ProposalView.svelte';
import { ReviewQueue } from '#lib/proposals/queue.svelte.ts';
import { detail, row } from './fixtures';

const patch = 'PATCH /api/v1/proposals/p1';
const bodyOf = async (r: Request) => JSON.parse(await r.text());

// An apply under way follows the event stream.
beforeEach(() => vi.stubGlobal('EventSource', FakeEventSource));
afterEach(() => vi.unstubAllGlobals());

describe('ProposalView', () => {
	it('shows the kind and source, the title and description to edit, why, and the movies', () => {
		stubApi({});
		render(ProposalView, {
			proposal: detail({
				type: 'director',
				why: {
					...detail().why,
					inCollectionCount: 1,
					collections: [{ title: 'Sci-fi', itemCount: 1 }]
				}
			})
		});
		expect(
			screen.getByText(/New collection · by director · suggested by auto-categorize/)
		).toBeInTheDocument();
		expect(screen.getByRole('textbox', { name: 'Title' })).toHaveValue('Alien');
		expect(screen.getByRole('textbox', { name: 'Description' })).toHaveValue('The Alien films.');
		const why = screen.getByRole('region', { name: 'Why Mithrandir suggested this' });
		expect(why).toHaveTextContent('Auto-categorize found 2 movies that belong together.');
		expect(why).toHaveTextContent('1 of them is already in a Plex collection: Sci-fi (1).');
		expect(screen.getByRole('heading', { name: '2 movies' })).toBeInTheDocument();
		const items = within(screen.getByRole('list', { name: 'Titles' }));
		expect(items.getAllByRole('listitem')).toHaveLength(2);
		expect(items.getByRole('listitem', { name: 'Aliens' })).toHaveTextContent('Aliens · 1986');
		expect(screen.getByRole('button', { name: 'Add a movie' })).toBeInTheDocument();
	});

	it('speaks of shows in a TV library and calls a studio group a network', () => {
		stubApi({});
		render(ProposalView, { proposal: detail({ type: 'studio', mediaType: 'show' }) });
		expect(screen.getByText(/New collection · by network/)).toBeInTheDocument();
		const why = screen.getByRole('region', { name: 'Why Mithrandir suggested this' });
		expect(why).toHaveTextContent('Auto-categorize found 2 shows that belong together.');
		expect(screen.getByRole('heading', { name: '2 shows' })).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Add a show' })).toBeInTheDocument();
	});

	it('shows an addition as adding to its collection, with no title to rename', () => {
		stubApi({});
		render(ProposalView, {
			proposal: detail({
				type: 'plex_collection',
				title: 'Add 2 movies to Space',
				outputId: 'o1',
				outputTitle: 'Space',
				outputItemCount: 5,
				outputPosters: [
					{ id: 'c1', title: 'Gravity' },
					{ id: 'c2', title: 'Moon' }
				],
				why: { ...detail().why, source: 'chat' }
			})
		});
		expect(screen.getByText(/Adds to an existing collection/)).toHaveTextContent(
			'Adds to an existing collection · suggested by chat'
		);
		// The collection as it is now, beside the films it gains.
		const target = screen.getByRole('region', { name: 'Existing collection' });
		expect(within(target).getByRole('link', { name: 'Space' })).toHaveAttribute(
			'href',
			'/collections/o1'
		);
		expect(
			within(target).getByRole('img', { name: 'Gravity, Moon and 3 more' })
		).toBeInTheDocument();
		expect(within(target).getByRole('img', { name: 'Alien and Aliens' })).toBeInTheDocument();
		expect(target).toHaveTextContent('5 movies now, 7 movies once you add these');
		expect(screen.queryByRole('textbox', { name: 'Title' })).not.toBeInTheDocument();
		expect(screen.getByRole('heading', { name: 'Add 2 movies to Space' })).toBeInTheDocument();
		expect(screen.getByRole('heading', { name: '2 movies to add' })).toBeInTheDocument();
		expect(screen.getByRole('textbox', { name: 'Description' })).toBeInTheDocument();
		const why = screen.getByRole('region', { name: 'Why Mithrandir suggested this' });
		expect(why).toHaveTextContent('Drafted in chat, to add 2 movies to Space.');
		expect(screen.getByRole('button', { name: 'Add a movie' })).toBeInTheDocument();
	});

	it('shows an applied addition with its collection as it is, and a gone one without it', () => {
		stubApi({});
		const addition = { outputId: 'o1', title: 'Add Moon to Space', itemCount: 1 };
		const { unmount } = render(ProposalView, {
			proposal: detail({
				...addition,
				items: [{ id: 'i1', title: 'Moon', year: 2009 }],
				outputTitle: 'Space',
				outputItemCount: 6,
				outputPosters: [{ id: 'c1', title: 'Gravity' }],
				state: 'applied',
				editable: false
			})
		});
		const target = screen.getByRole('region', { name: 'Existing collection' });
		expect(target).toHaveTextContent(/6 movies$/);
		expect(screen.getByRole('heading', { name: '1 movie' })).toBeInTheDocument();
		unmount();

		// A collection Mithrandir no longer manages has no name or posters to show.
		render(ProposalView, { proposal: detail(addition) });
		expect(screen.getByText(/Adds to an existing collection/)).toBeInTheDocument();
		expect(screen.queryByRole('region', { name: 'Existing collection' })).not.toBeInTheDocument();
	});

	it('removes a movie by saving the remaining list, and tells the queue', async () => {
		const changed = detail({ items: [{ id: 'i1', title: 'Alien', year: 1979 }], itemCount: 1 });
		const seen = stubApi({ [patch]: { status: 200, body: changed } });
		const onchange = vi.fn();
		render(ProposalView, { proposal: detail(), onchange });
		await fireEvent.click(screen.getByRole('button', { name: 'Remove Aliens' }));
		expect(await bodyOf(seen[0])).toEqual({ itemIds: ['i1'] });
		await vi.waitFor(() =>
			expect(screen.queryByRole('listitem', { name: 'Aliens' })).not.toBeInTheDocument()
		);
		expect(onchange).toHaveBeenCalledExactlyOnceWith(changed);
	});

	it('tells a queue that holds the proposal once per change, not in a loop', async () => {
		// The Review page's handler updates the queue's row for the proposal,
		// which reads and writes the queue's state.
		const changed = detail({ items: [{ id: 'i1', title: 'Alien', year: 1979 }], itemCount: 1 });
		stubApi({ [patch]: { status: 200, body: changed } });
		const queue = new ReviewQueue();
		queue.proposals = [row()];
		const onchange = vi.fn((p) => queue.update(p));
		render(ProposalView, { proposal: detail(), onchange });
		await fireEvent.click(screen.getByRole('button', { name: 'Remove Aliens' }));
		await vi.waitFor(() => expect(queue.proposals[0].itemCount).toBe(1));
		await new Promise((r) => setTimeout(r, 0));
		expect(onchange).toHaveBeenCalledTimes(1);
	});

	it('takes one edit at a time, so a quick second remove cannot undo the first', async () => {
		let answer: (r: Reply) => void = () => {};
		const seen = stubApi({
			[patch]: () => new Promise<Reply>((resolve) => (answer = resolve))
		});
		render(ProposalView, { proposal: detail() });
		await fireEvent.click(screen.getByRole('button', { name: 'Remove Aliens' }));
		const other = screen.getByRole('button', { name: 'Remove Alien' });
		expect(other).toBeDisabled();
		await fireEvent.click(other);
		expect(seen).toHaveLength(1);

		answer({ status: 200, body: detail({ items: [{ id: 'i1', title: 'Alien', year: 1979 }] }) });
		await vi.waitFor(() =>
			expect(screen.getByRole('button', { name: 'Remove Alien' })).toBeEnabled()
		);
		expect(screen.queryByRole('listitem', { name: 'Aliens' })).not.toBeInTheDocument();
	});

	it('adds a movie from the Add a movie tile', async () => {
		const added = detail({
			items: [...detail().items!, { id: 'i3', title: 'Alien 3', year: 1992 }]
		});
		const seen = stubApi({
			'GET /api/v1/libraries/l1/items': {
				status: 200,
				body: {
					items: [
						{ id: 'i2', title: 'Aliens', year: 1986 },
						{ id: 'i3', title: 'Alien 3', year: 1992 }
					],
					total: 2,
					offset: 0,
					limit: 10
				}
			},
			[patch]: { status: 200, body: added }
		});
		render(ProposalView, { proposal: detail() });
		await fireEvent.click(screen.getByRole('button', { name: 'Add a movie' }));
		const dialog = within(await screen.findByRole('dialog', { name: 'Add a movie' }));
		await fireEvent.input(dialog.getByRole('combobox', { name: 'Search the library' }), {
			target: { value: 'alien' }
		});
		const results = within(dialog.getByRole('listbox', { name: 'Search results' }));
		const alien3 = await results.findByRole('option', { name: /Alien 3/ });
		expect(new URL(seen[0].url).searchParams.get('q')).toBe('alien');
		// Aliens is already in the proposal, so it shows as added.
		expect(results.getByRole('option', { name: /Aliens/ })).toHaveAttribute(
			'aria-disabled',
			'true'
		);

		await fireEvent.click(alien3);
		expect(await bodyOf(seen[1])).toEqual({ itemIds: ['i1', 'i2', 'i3'] });
		expect(
			await screen.findByRole('listitem', { name: 'Alien 3' }, { timeout: 1000 })
		).toBeInTheDocument();
	});

	it('renames in place when Enter is pressed', async () => {
		const seen = stubApi({ [patch]: { status: 200, body: detail({ title: 'Alien movies' }) } });
		render(ProposalView, { proposal: detail() });
		const input = screen.getByRole('textbox', { name: 'Title' });
		await fireEvent.input(input, { target: { value: 'Alien movies' } });
		await fireEvent.keyDown(input, { key: 'Enter' });
		await fireEvent.blur(input);
		expect(await bodyOf(seen[0])).toEqual({ title: 'Alien movies' });
		await vi.waitFor(() => expect(input).toHaveValue('Alien movies'));
	});

	it('edits the description in place', async () => {
		const seen = stubApi({
			[patch]: { status: 200, body: detail({ explanation: 'Ridley Scott and after.' }) }
		});
		render(ProposalView, { proposal: detail() });
		const input = screen.getByRole('textbox', { name: 'Description' });
		await fireEvent.input(input, { target: { value: 'Ridley Scott and after.' } });
		await fireEvent.blur(input);
		expect(await bodyOf(seen[0])).toEqual({ explanation: 'Ridley Scott and after.' });
	});

	it('keeps the full description across lines and restores it on Escape', async () => {
		const explanation = 'The Alien films.\nFrom Alien to Aliens.';
		const seen = stubApi({});
		render(ProposalView, { proposal: detail({ explanation }) });
		const input = screen.getByRole('textbox', { name: 'Description' });
		expect(input).toHaveValue(explanation);
		input.focus();
		await fireEvent.input(input, { target: { value: 'Changed' } });
		await fireEvent.keyDown(input, { key: 'Enter', isComposing: true });
		expect(input).toHaveFocus();
		await fireEvent.keyDown(input, { key: 'Enter', shiftKey: true });
		expect(input).toHaveFocus();
		await fireEvent.keyDown(input, { key: 'Escape' });
		await fireEvent.blur(input);
		expect(input).toHaveValue(explanation);
		expect(seen).toHaveLength(0);
	});

	it('puts the old title back when a rename is refused', async () => {
		stubApi({
			[patch]: { status: 409, body: { detail: 'This proposal can no longer be edited.' } },
			'GET /api/v1/proposals/p1': { status: 200, body: detail() }
		});
		render(ProposalView, { proposal: detail() });
		const input = screen.getByRole('textbox', { name: 'Title' });
		await fireEvent.input(input, { target: { value: 'Late' } });
		await fireEvent.blur(input);
		await vi.waitFor(() => expect(input).toHaveValue('Alien'));
	});

	it('locks editing once apply has started', () => {
		stubApi({});
		render(ProposalView, { proposal: detail({ state: 'applying', editable: false }) });
		expect(screen.getByText('This proposal can no longer be edited.')).toBeInTheDocument();
		expect(screen.getByRole('heading', { name: 'Alien' })).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: /Remove/ })).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Add a movie' })).not.toBeInTheDocument();
		expect(screen.queryByRole('textbox', { name: 'Title' })).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Approve for later' })).not.toBeInTheDocument();
	});
});
