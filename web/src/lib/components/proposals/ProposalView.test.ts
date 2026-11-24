import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FakeEventSource } from '$lib/testing/eventsource';
import { stubApi, type Reply } from '$lib/testing/fetch';
import ProposalView from './ProposalView.svelte';
import { detail } from './fixtures';

const patch = 'PATCH /api/v1/proposals/p1';
const bodyOf = async (r: Request) => JSON.parse(await r.text());

// An apply under way follows the event stream.
beforeEach(() => vi.stubGlobal('EventSource', FakeEventSource));
afterEach(() => vi.unstubAllGlobals());

describe('ProposalView', () => {
	it('shows the items with posters and titles, and the allowed moves', () => {
		stubApi({});
		render(ProposalView, { proposal: detail() });
		expect(screen.getByRole('heading', { name: 'Alien' })).toBeInTheDocument();
		const items = within(screen.getByRole('list', { name: 'Titles' }));
		expect(items.getAllByRole('listitem')).toHaveLength(2);
		expect(items.getByRole('listitem', { name: 'Aliens' })).toHaveTextContent('1986');
		expect(screen.getByRole('button', { name: 'Approve' })).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Reject' })).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Re-stage' })).not.toBeInTheDocument();
	});

	it('removes an item by saving the remaining list', async () => {
		const seen = stubApi({
			[patch]: { status: 200, body: detail({ items: [{ id: 'i1', title: 'Alien', year: 1979 }] }) }
		});
		render(ProposalView, { proposal: detail() });
		await fireEvent.click(screen.getByRole('button', { name: 'Remove Aliens' }));
		expect(await bodyOf(seen[0])).toEqual({ itemIds: ['i1'] });
		await vi.waitFor(() =>
			expect(screen.queryByRole('listitem', { name: 'Aliens' })).not.toBeInTheDocument()
		);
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

	it('searches the library and adds a title', async () => {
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
		await fireEvent.input(screen.getByRole('searchbox', { name: 'Search the library' }), {
			target: { value: 'alien' }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Search' }));
		const results = within(await screen.findByRole('list', { name: 'Search results' }));
		expect(new URL(seen[0].url).searchParams.get('q')).toBe('alien');
		expect(results.queryByText('Aliens')).not.toBeInTheDocument();

		await fireEvent.click(results.getByRole('button', { name: 'Add Alien 3' }));
		expect(await bodyOf(seen[1])).toEqual({ itemIds: ['i1', 'i2', 'i3'] });
		expect(
			await screen.findByRole('listitem', { name: 'Alien 3' }, { timeout: 1000 })
		).toBeInTheDocument();
	});

	it('renames the proposal', async () => {
		const seen = stubApi({ [patch]: { status: 200, body: detail({ title: 'Alien films' }) } });
		render(ProposalView, { proposal: detail() });
		const input = screen.getByRole('textbox', { name: 'Title' });
		await fireEvent.input(input, { target: { value: 'Alien films' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Rename' }));
		expect(await bodyOf(seen[0])).toEqual({ title: 'Alien films' });
		expect(await screen.findByRole('heading', { name: 'Alien films' })).toBeInTheDocument();
	});

	it('approves, then offers re-stage and reject', async () => {
		const seen = stubApi({
			'POST /api/v1/proposals/p1/state': { status: 200, body: detail({ state: 'approved' }) }
		});
		render(ProposalView, { proposal: detail() });
		await fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
		expect(await bodyOf(seen[0])).toEqual({ state: 'approved' });
		expect(await screen.findByRole('button', { name: 'Re-stage' })).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Approve' })).not.toBeInTheDocument();
	});

	it('shows why a move was refused and reloads the proposal', async () => {
		stubApi({
			'POST /api/v1/proposals/p1/state': {
				status: 409,
				body: { detail: 'The proposal changed; reload it.' }
			},
			'GET /api/v1/proposals/p1': { status: 200, body: detail({ state: 'rejected' }) }
		});
		render(ProposalView, { proposal: detail() });
		await fireEvent.click(screen.getByRole('button', { name: 'Reject' }));
		expect(await screen.findByRole('button', { name: 'Re-stage' })).toBeInTheDocument();
	});

	it('locks editing once apply has started', () => {
		stubApi({});
		render(ProposalView, { proposal: detail({ state: 'applying', editable: false }) });
		expect(screen.getByText('This proposal can no longer be edited.')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: /Remove/ })).not.toBeInTheDocument();
		expect(screen.queryByRole('textbox', { name: 'Title' })).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Approve' })).not.toBeInTheDocument();
	});
});
