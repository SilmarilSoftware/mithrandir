import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ReviewQueue } from '$lib/proposals/queue.svelte';
import { FakeEventSource } from '$lib/testing/eventsource';
import { stubApi } from '$lib/testing/fetch';
import ProposalQueue from './ProposalQueue.svelte';
import { detail, row } from './fixtures';

const route = 'GET /api/v1/libraries/l1/proposals';
const list = (...proposals: ReturnType<typeof row>[]) => ({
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
const show = (name: string) => screen.getByRole('group', { name });

beforeEach(() => vi.stubGlobal('EventSource', FakeEventSource));
afterEach(() => vi.unstubAllGlobals());

describe('ProposalQueue', () => {
	it('lists proposals under Waiting, In Plex and Rejected, with counts', async () => {
		stubApi({
			[route]: list(
				row(),
				row({ id: 'p2', title: 'Bond', state: 'approved', source: 'chat' }),
				row({ id: 'p3', title: 'Rocky', state: 'applied' }),
				row({ id: 'p4', title: 'Saw', state: 'rejected' })
			)
		});
		render(ProposalQueue, { queue: new ReviewQueue('l1'), currentId: 'p1' });
		const rows = within(await screen.findByRole('list', { name: 'Proposals' }));
		const tabs = within(show('Show'));
		expect(tabs.getByRole('button', { name: 'Waiting 2' })).toHaveAttribute('aria-pressed', 'true');
		expect(tabs.getByRole('button', { name: 'In Plex 1' })).toBeInTheDocument();
		expect(tabs.getByRole('button', { name: 'Rejected 1' })).toBeInTheDocument();

		const alien = rows.getByRole('link', { name: 'Alien' });
		expect(alien).toHaveAttribute('href', '/review/p1');
		expect(alien).toHaveAttribute('aria-current', 'page');
		expect(alien).toHaveAccessibleDescription('Auto-categorize · 2 films');
		expect(rows.getByRole('link', { name: 'Bond' })).toHaveAccessibleDescription(
			'Chat · 2 films, Approved'
		);
		expect(rows.queryByText('Rocky')).not.toBeInTheDocument();

		await fireEvent.click(tabs.getByRole('button', { name: 'In Plex 1' }));
		expect(screen.getByRole('link', { name: 'Rocky' })).toBeInTheDocument();
		expect(screen.queryByRole('link', { name: 'Alien' })).not.toBeInTheDocument();
	});

	it('draws a poster stack that counts every film, not only the ones it has', async () => {
		stubApi({ [route]: list(row({ itemCount: 9 })) });
		render(ProposalQueue, { queue: new ReviewQueue('l1') });
		const link = await screen.findByRole('link', { name: 'Alien' });
		expect(link).toHaveTextContent('+7');
		expect(link.querySelectorAll('img')).toHaveLength(2);
	});

	it('follows a change from the proposal pane without a reload', async () => {
		const seen = stubApi({ [route]: list(row()) });
		const queue = new ReviewQueue('l1');
		render(ProposalQueue, { queue });
		await screen.findByRole('link', { name: 'Alien' });
		queue.update(detail({ title: 'Alien films', state: 'rejected', editable: false }));
		await vi.waitFor(() =>
			expect(within(show('Show')).getByRole('button', { name: 'Rejected 1' })).toBeInTheDocument()
		);
		expect(screen.queryByRole('link', { name: 'Alien films' })).not.toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Rejected 1' }));
		expect(screen.getByRole('link', { name: 'Alien films' })).toBeInTheDocument();
		expect(seen).toHaveLength(1);
	});

	it('loads new proposals when a categorize job succeeds or the stream reconnects', async () => {
		const seen = stubApi({
			[route]: [list(), list(row()), list(row(), row({ id: 'p2', title: 'Bond' }))]
		});
		render(ProposalQueue, { queue: new ReviewQueue('l1') });
		expect(await screen.findByText(/Nothing is waiting/)).toBeInTheDocument();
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
		const page = Array.from({ length: 200 }, (_, i) => row({ id: `a${i}`, title: `A${i}` }));
		const seen = stubApi({ [route]: [list(...page), list(row({ id: 'z', title: 'Last' }))] });
		render(ProposalQueue, { queue: new ReviewQueue('l1') });
		expect(await screen.findByRole('button', { name: 'Waiting 201' })).toBeInTheDocument();
		expect(new URL(seen[1].url).searchParams.get('offset')).toBe('200');
	});

	it('shows a failure with a retry', async () => {
		stubApi({ [route]: { status: 404, body: { detail: 'Library not found' } } });
		render(ProposalQueue, { queue: new ReviewQueue('l1') });
		expect(await screen.findByRole('alert')).toHaveTextContent('Library not found');
	});
});
