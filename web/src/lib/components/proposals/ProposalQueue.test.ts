import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FakeEventSource } from '$lib/testing/eventsource';
import { stubApi } from '$lib/testing/fetch';
import ProposalQueue from './ProposalQueue.svelte';
import { summary } from './fixtures';

const route = 'GET /api/v1/libraries/l1/proposals';
const list = (...proposals: ReturnType<typeof summary>[]) => ({
	status: 200,
	body: { proposals, offset: 0, limit: 200 }
});
const job = (status: string, type = 'proposals.categorize') => ({
	id: 'j1',
	type,
	status,
	attempts: 1,
	progressDone: 0,
	progressTotal: 0
});

beforeEach(() => vi.stubGlobal('EventSource', FakeEventSource));
afterEach(() => vi.unstubAllGlobals());

describe('ProposalQueue', () => {
	it('counts proposals by state and filters the list', async () => {
		stubApi({
			[route]: list(
				summary(),
				summary({ id: 'p2', title: 'Bond', state: 'approved' }),
				summary({ id: 'p3', title: 'Rocky', state: 'staged' })
			)
		});
		render(ProposalQueue, { libraryId: 'l1' });
		const filter = within(await screen.findByRole('group', { name: 'Filter by state' }));
		expect(filter.getByRole('button', { name: 'Staged 2' })).toHaveAttribute(
			'aria-pressed',
			'true'
		);
		expect(filter.queryByRole('button', { name: /Applied/ })).not.toBeInTheDocument();

		const rows = within(screen.getByRole('list', { name: 'Proposals' }));
		expect(rows.getByRole('link', { name: 'Alien' })).toHaveAttribute('href', '/proposals/p1');
		expect(
			within(rows.getByRole('listitem', { name: 'Alien' })).getByText(
				'2 items · series · collection'
			)
		).toBeInTheDocument();
		expect(rows.queryByText('Bond')).not.toBeInTheDocument();

		await fireEvent.click(filter.getByRole('button', { name: 'Approved 1' }));
		expect(screen.getByRole('link', { name: 'Bond' })).toBeInTheDocument();
		expect(screen.queryByRole('link', { name: 'Alien' })).not.toBeInTheDocument();
	});

	it('loads new proposals when a categorize job succeeds or the stream reconnects', async () => {
		const seen = stubApi({
			[route]: [list(), list(summary()), list(summary(), summary({ id: 'p2', title: 'Bond' }))]
		});
		render(ProposalQueue, { libraryId: 'l1' });
		expect(await screen.findByText('Nothing here')).toBeInTheDocument();
		const stream = FakeEventSource.last!;
		expect(stream.url).toBe('/api/v1/events');

		stream.send('ready', {});
		stream.send('job', job('running'));
		stream.send('job', job('succeeded', 'plex.sync'));
		expect(seen).toHaveLength(1);

		stream.send('job', job('succeeded'));
		expect(await screen.findByRole('link', { name: 'Alien' })).toBeInTheDocument();

		stream.send('ready', {});
		expect(await screen.findByRole('link', { name: 'Bond' })).toBeInTheDocument();
		expect(seen).toHaveLength(3);
	});

	it('pages through long queues', async () => {
		const page = Array.from({ length: 200 }, (_, i) => summary({ id: `a${i}`, title: `A${i}` }));
		const seen = stubApi({ [route]: [list(...page), list(summary({ id: 'z', title: 'Last' }))] });
		render(ProposalQueue, { libraryId: 'l1' });
		expect(await screen.findByRole('button', { name: 'Staged 201' })).toBeInTheDocument();
		expect(new URL(seen[1].url).searchParams.get('offset')).toBe('200');
	});

	it('shows a failure with a retry', async () => {
		stubApi({ [route]: { status: 404, body: { detail: 'Library not found' } } });
		render(ProposalQueue, { libraryId: 'l1' });
		expect(await screen.findByRole('alert')).toHaveTextContent('Library not found');
	});
});
