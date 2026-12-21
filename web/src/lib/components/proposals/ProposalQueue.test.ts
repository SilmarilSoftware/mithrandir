import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { libraryFilter, ReviewQueue } from '#lib/proposals/queue.svelte.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import ProposalQueue from './ProposalQueue.svelte';
import { detail, row } from './fixtures';
import { dropdownOptions, openDropdown, pickOption } from '#lib/testing/dropdown.ts';

const route = 'GET /api/v1/proposals';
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
const libraries = [
	{ id: 'l1', title: 'Movies' },
	{ id: 'l2', title: 'Anime' }
];
const mixed = () =>
	list(
		row(),
		row({ id: 'p2', title: 'Akira', libraryId: 'l2', libraryTitle: 'Anime' }),
		row({ id: 'p3', title: 'Rocky', state: 'applied' }),
		row({ id: 'p4', title: 'Totoro', libraryId: 'l2', libraryTitle: 'Anime', state: 'rejected' })
	);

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
		render(ProposalQueue, { queue: new ReviewQueue(), currentId: 'p1' });
		const rows = within(await screen.findByRole('list', { name: 'Proposals' }));
		const tabs = within(show('Show'));
		expect(tabs.getByRole('button', { name: 'Waiting 2' })).toHaveAttribute('aria-pressed', 'true');
		expect(tabs.getByRole('button', { name: 'In Plex 1' })).toBeInTheDocument();
		expect(tabs.getByRole('button', { name: 'Rejected 1' })).toBeInTheDocument();

		const alien = rows.getByRole('link', { name: 'Alien' });
		expect(alien).toHaveAttribute('href', '/review/p1');
		expect(alien).toHaveAttribute('aria-current', 'page');
		expect(alien).toHaveAccessibleDescription('Auto-categorize · 2 movies');
		expect(rows.getByRole('link', { name: 'Bond' })).toHaveAccessibleDescription(
			'Chat · 2 movies, Approved'
		);
		expect(rows.queryByText('Rocky')).not.toBeInTheDocument();

		await fireEvent.click(tabs.getByRole('button', { name: 'In Plex 1' }));
		expect(screen.getByRole('link', { name: 'Rocky' })).toBeInTheDocument();
		expect(screen.queryByRole('link', { name: 'Alien' })).not.toBeInTheDocument();
	});

	it('scrolls the open proposal into view in the list, which scrolls on its own', async () => {
		const scrolled: string[] = [];
		vi.spyOn(HTMLElement.prototype, 'scrollIntoView').mockImplementation(function (
			this: HTMLElement
		) {
			scrolled.push(this.getAttribute('aria-label') ?? '');
		});
		stubApi({ [route]: list(row(), row({ id: 'p2', title: 'Bond' })) });
		const { rerender } = render(ProposalQueue, { queue: new ReviewQueue(), currentId: 'p2' });
		await screen.findByRole('list', { name: 'Proposals' });
		expect(scrolled).toEqual(['Bond']);

		// Opening another proposal brings its row into view too.
		await rerender({ currentId: 'p1' });
		expect(scrolled).toEqual(['Bond', 'Alien']);
	});

	it('draws a poster stack that counts every movie in its label, and the count only in the text', async () => {
		stubApi({ [route]: list(row({ itemCount: 9 })) });
		render(ProposalQueue, { queue: new ReviewQueue() });
		const link = await screen.findByRole('link', { name: 'Alien' });
		expect(
			within(link).getByRole('img', { hidden: true, name: /and 7 more$/ })
		).toBeInTheDocument();
		expect(link).toHaveTextContent('9 movies');
		expect(link).not.toHaveTextContent('+7');
		expect(link.querySelectorAll('img')).toHaveLength(2);
	});

	it('marks an addition with the collection it adds to, and a new collection not at all', async () => {
		stubApi({
			[route]: list(
				row(),
				row({ id: 'p2', title: 'Add Moon to Space', outputId: 'o1', outputTitle: 'Space' }),
				row({ id: 'p3', title: 'Add Up to Pixar', outputId: 'o2' })
			)
		});
		render(ProposalQueue, { queue: new ReviewQueue() });
		const addition = await screen.findByRole('link', { name: 'Add Moon to Space' });
		expect(addition).toHaveTextContent('Adds to Space');
		expect(addition).toHaveAccessibleDescription('Adds to Space Auto-categorize · 2 movies');
		// A collection Mithrandir no longer manages still reads as an addition.
		expect(screen.getByRole('link', { name: 'Add Up to Pixar' })).toHaveTextContent(
			'Adds to a collection'
		);
		expect(screen.getByRole('link', { name: 'Alien' })).not.toHaveTextContent('Adds to');
	});

	it('follows a change from the proposal pane without a reload', async () => {
		const seen = stubApi({ [route]: list(row()) });
		const queue = new ReviewQueue();
		render(ProposalQueue, { queue });
		await screen.findByRole('link', { name: 'Alien' });
		queue.update(detail({ title: 'Alien movies', state: 'rejected', editable: false }));
		await vi.waitFor(() =>
			expect(within(show('Show')).getByRole('button', { name: 'Rejected 1' })).toBeInTheDocument()
		);
		expect(screen.queryByRole('link', { name: 'Alien movies' })).not.toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Rejected 1' }));
		expect(screen.getByRole('link', { name: 'Alien movies' })).toBeInTheDocument();
		expect(seen).toHaveLength(1);
	});

	it('keeps a decision open until a filter excludes its updated row', async () => {
		stubApi({ [route]: mixed() });
		const queue = new ReviewQueue('l1');
		const onfilteredout = vi.fn();
		render(ProposalQueue, { queue, libraries, currentId: 'p1', onfilteredout });
		await screen.findByRole('link', { name: 'Alien' });

		queue.update(detail({ state: 'applied', editable: false }));
		await fireEvent.click(await screen.findByRole('button', { name: 'In Plex 2' }));
		await pickOption(screen.getByRole('combobox', { name: 'Library' }), 'All libraries');
		expect(onfilteredout).not.toHaveBeenCalled();

		await fireEvent.click(screen.getByRole('button', { name: 'Waiting 1' }));
		expect(screen.getByRole('link', { name: 'Akira' })).toBeInTheDocument();
		expect(onfilteredout).toHaveBeenCalledOnce();
	});

	it('loads new proposals when the stream is ready, a categorize job succeeds or the stream reconnects', async () => {
		const seen = stubApi({
			[route]: [
				list(),
				list(row()),
				list(row(), row({ id: 'p2', title: 'Bond' })),
				list(row(), row({ id: 'p2', title: 'Bond' }), row({ id: 'p3', title: 'Cars' }))
			]
		});
		render(ProposalQueue, { queue: new ReviewQueue() });
		expect(await screen.findByText(/Nothing is waiting/)).toBeInTheDocument();
		const stream = FakeEventSource.last!;
		expect(stream.url).toBe('/api/v1/events');

		// A run that finished before the stream listened sent its event to no
		// one: the first ready loads what it staged.
		stream.send('ready', {});
		expect(await screen.findByRole('link', { name: 'Alien' })).toBeInTheDocument();
		expect(seen).toHaveLength(2);

		stream.send('job', job('running'));
		stream.send('job', job('succeeded', 'plex.sync'));
		expect(seen).toHaveLength(2);

		stream.send('job', job('succeeded'));
		expect(await screen.findByRole('link', { name: 'Bond' })).toBeInTheDocument();

		stream.send('ready', {});
		expect(await screen.findByRole('link', { name: 'Cars' })).toBeInTheDocument();
		expect(seen).toHaveLength(4);
	});

	it('loads a proposal an agent staged over MCP, and recounts the waiting ones', async () => {
		const seen = stubApi({
			[route]: [list(), list(row({ id: 'p9', title: 'Agent Picks', source: 'agent' }))],
			'GET /api/v1/libraries': { status: 200, body: { libraries: [] } }
		});
		render(ProposalQueue, { queue: new ReviewQueue() });
		expect(await screen.findByText(/Nothing is waiting/)).toBeInTheDocument();
		FakeEventSource.last!.send('staged', { proposalId: 'p9', libraryId: 'lib-1' });
		expect(await screen.findByRole('link', { name: 'Agent Picks' })).toBeInTheDocument();
		await vi.waitFor(() =>
			expect(seen.some((r) => new URL(r.url).pathname === '/api/v1/libraries')).toBe(true)
		);
	});

	it('shows the load started last when two overlap', async () => {
		const slow = Promise.withResolvers<void>();
		let calls = 0;
		stubApi({
			[route]: async () => {
				if (++calls === 1) {
					await slow.promise;
					return list(row({ id: 'p0', title: 'Old' }));
				}
				return list(row({ id: 'p1', title: 'New' }));
			}
		});
		const queue = new ReviewQueue();
		const older = queue.load();
		await queue.load();
		slow.resolve();
		await older;
		expect(queue.proposals.map((p) => p.title)).toEqual(['New']);
	});

	it('pages through long queues', async () => {
		const page = Array.from({ length: 200 }, (_, i) => row({ id: `a${i}`, title: `A${i}` }));
		const seen = stubApi({ [route]: [list(...page), list(row({ id: 'z', title: 'Last' }))] });
		render(ProposalQueue, { queue: new ReviewQueue() });
		expect(await screen.findByRole('button', { name: 'Waiting 201' })).toBeInTheDocument();
		expect(new URL(seen[1].url).searchParams.get('offset')).toBe('200');
	});

	it('shows a failure with a retry', async () => {
		stubApi({ [route]: { status: 404, body: { detail: 'Proposals not found' } } });
		render(ProposalQueue, { queue: new ReviewQueue() });
		expect(await screen.findByRole('alert')).toHaveTextContent('Proposals not found');
	});

	it('lists every library together, each row naming its library', async () => {
		const seen = stubApi({ [route]: mixed() });
		render(ProposalQueue, { queue: new ReviewQueue(), libraries });
		const rows = within(await screen.findByRole('list', { name: 'Proposals' }));
		expect(new URL(seen[0].url).searchParams.get('library')).toBeNull();
		const filter = screen.getByRole('combobox', { name: 'Library' });
		expect(filter).toHaveTextContent('All libraries');
		expect(await dropdownOptions(filter)).toEqual(['All libraries', 'Movies', 'Anime']);
		expect(within(show('Show')).getByRole('button', { name: 'Waiting 2' })).toBeInTheDocument();
		expect(rows.getByRole('link', { name: 'Alien' })).toHaveAccessibleDescription(
			'Movies · Auto-categorize · 2 movies'
		);
		expect(rows.getByRole('link', { name: 'Akira' })).toHaveAccessibleDescription(
			'Anime · Auto-categorize · 2 movies'
		);
	});

	it('groups the filter by server and names each row’s server with two servers', async () => {
		stubApi({ [route]: mixed() });
		const two = [
			{ id: 'l1', title: 'Movies', serverName: 'choicetv' },
			{ id: 'l2', title: 'Anime', serverName: 'JVision' }
		];
		render(ProposalQueue, { queue: new ReviewQueue(), libraries: two });
		const rows = within(await screen.findByRole('list', { name: 'Proposals' }));
		const filter = screen.getByRole('combobox', { name: 'Library' });
		const list = within(await openDropdown(filter));
		expect(list.getByRole('group', { name: 'choicetv' })).toHaveTextContent('Movies');
		expect(list.getByRole('group', { name: 'JVision' })).toHaveTextContent('Anime');
		expect(rows.getByRole('link', { name: 'Akira' })).toHaveAccessibleDescription(
			'Anime · JVision · Auto-categorize · 2 movies'
		);
	});

	it('narrows the list and the counts to the library picked', async () => {
		const seen = stubApi({ [route]: mixed() });
		render(ProposalQueue, { queue: new ReviewQueue(), libraries });
		await screen.findByRole('list', { name: 'Proposals' });
		await pickOption(screen.getByRole('combobox', { name: 'Library' }), 'Anime');
		const tabs = within(show('Show'));
		expect(tabs.getByRole('button', { name: 'Waiting 1' })).toBeInTheDocument();
		expect(tabs.getByRole('button', { name: 'In Plex 0' })).toBeInTheDocument();
		expect(tabs.getByRole('button', { name: 'Rejected 1' })).toBeInTheDocument();
		expect(screen.queryByRole('link', { name: 'Alien' })).not.toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Akira' })).toHaveAccessibleDescription(
			'Auto-categorize · 2 movies'
		);
		expect(seen).toHaveLength(1);
	});

	it('opens on the library a link names, or on all of them for one it does not know', async () => {
		expect(libraryFilter(libraries, 'l2')).toBe('l2');
		expect(libraryFilter(libraries, 'gone')).toBe('');
		expect(libraryFilter(libraries, null)).toBe('');

		stubApi({ [route]: mixed() });
		render(ProposalQueue, { queue: new ReviewQueue(libraryFilter(libraries, 'l2')), libraries });
		expect(await screen.findByRole('link', { name: 'Akira' })).toBeInTheDocument();
		expect(screen.getByRole('combobox', { name: 'Library' })).toHaveTextContent('Anime');
		expect(screen.getByRole('button', { name: 'Waiting 1' })).toBeInTheDocument();
	});

	it('shows no library filter or names to someone with one library', async () => {
		stubApi({ [route]: list(row(), row({ id: 'p2', title: 'Bond' })) });
		render(ProposalQueue, { queue: new ReviewQueue(), libraries: libraries.slice(0, 1) });
		const alien = await screen.findByRole('link', { name: 'Alien' });
		expect(screen.queryByRole('combobox', { name: 'Library' })).not.toBeInTheDocument();
		expect(alien).toHaveAccessibleDescription('Auto-categorize · 2 movies');
	});

	it('deletes every rejected proposal of the library picked, after asking once', async () => {
		const seen = stubApi({
			[route]: list(
				row(),
				row({ id: 'p2', title: 'Saw', state: 'rejected' }),
				row({ id: 'p3', title: 'Hook', state: 'rejected' }),
				row({
					id: 'p4',
					title: 'Totoro',
					libraryId: 'l2',
					libraryTitle: 'Anime',
					state: 'rejected'
				})
			),
			'DELETE /api/v1/proposals': { status: 200, body: { deleted: 2 } }
		});
		const onremoved = vi.fn();
		render(ProposalQueue, { queue: new ReviewQueue('l1'), libraries, onremoved });
		await screen.findByRole('list', { name: 'Proposals' });
		expect(screen.queryByRole('button', { name: 'Delete all rejected' })).not.toBeInTheDocument();
		await fireEvent.click(screen.getByRole('button', { name: 'Rejected 2' }));

		await fireEvent.click(screen.getByRole('button', { name: 'Delete all rejected' }));
		const dialog = await screen.findByRole('dialog', { name: 'Delete all rejected?' });
		expect(dialog).toHaveTextContent(
			'Delete 2 rejected proposals? They go away for good. Nothing in Plex changes.'
		);
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Delete all' }));
		await vi.waitFor(() => expect(onremoved).toHaveBeenCalledWith(['p2', 'p3']));
		const sent = new URL(seen[1].url);
		expect([
			seen[1].method,
			sent.searchParams.get('state'),
			sent.searchParams.get('library')
		]).toEqual(['DELETE', 'rejected', 'l1']);
		expect(screen.getByRole('button', { name: 'Rejected 0' })).toBeInTheDocument();
		expect(screen.getByText('Nothing has been rejected.')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Delete all rejected' })).not.toBeInTheDocument();

		await pickOption(screen.getByRole('combobox', { name: 'Library' }), 'Anime');
		expect(screen.getByRole('button', { name: 'Rejected 1' })).toBeInTheDocument();
	});

	it('drops a deleted row and picks the next one in its tab', () => {
		const queue = new ReviewQueue();
		queue.proposals = [
			row({ id: 'a', state: 'rejected' }),
			row({ id: 'b', state: 'staged' }),
			row({ id: 'c', state: 'rejected' })
		];
		expect(queue.remove('a', 'rejected')?.id).toBe('c');
		expect(queue.remove('c', 'rejected')).toBeUndefined();
		expect(queue.counts).toEqual({ waiting: 1, in_plex: 0, rejected: 0 });
	});
});
