import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Job } from '#lib/events.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { toasts } from '../ui/toast.svelte';
import { stubApi, type Reply } from '#lib/testing/fetch.ts';
import ProposalView from './ProposalView.svelte';
import { detail } from './fixtures';

const applyRoute = 'POST /api/v1/proposals/p1/add-to-plex';
const stateRoute = 'POST /api/v1/proposals/p1/state';
const bodyOf = async (r: Request) => JSON.parse(await r.text());
const getRoute = 'GET /api/v1/proposals/p1';
const plexUrl =
	'https://app.plex.tv/desktop/#!/server/pms-1/details?key=%2Flibrary%2Fmetadata%2F9001';

const job = (over: Partial<Job> = {}): Job => ({
	id: 'j1',
	type: 'output.apply',
	status: 'queued',
	attempts: 0,
	progressDone: 0,
	progressTotal: 0,
	...over
});
const started: Reply = { status: 202, body: { job: job(), started: true, approved: true } };

beforeEach(() => {
	toasts.length = 0;
	FakeEventSource.last = undefined;
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => vi.unstubAllGlobals());

const addButton = () => screen.getByRole('button', { name: 'Add to Plex' });

async function confirmApply() {
	await fireEvent.click(addButton());
	const dialog = await screen.findByRole('dialog', { name: 'Add to Plex?' });
	await fireEvent.click(within(dialog).getByRole('button', { name: 'Add it' }));
}

describe('The review bar', () => {
	it('offers Reject, Approve for later and Add to Plex on a waiting proposal', async () => {
		const seen = stubApi({ [stateRoute]: { status: 200, body: detail({ state: 'approved' }) } });
		render(ProposalView, { proposal: detail() });
		expect(screen.getByText('Nothing changes in Plex until you add it.')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Reject' })).toBeInTheDocument();
		expect(addButton()).toBeEnabled();

		await fireEvent.click(screen.getByRole('button', { name: 'Approve for later' }));
		expect(await bodyOf(seen[0])).toEqual({ state: 'approved' });
		expect(await screen.findByText(/Approved for later\./)).toHaveTextContent(
			'Nothing changes in Plex until you add it.'
		);
		expect(screen.getByRole('button', { name: 'Move back to Waiting' })).toBeInTheDocument();
		expect(addButton()).toBeEnabled();
	});

	it('rejects, then offers only to move it back to Waiting', async () => {
		const seen = stubApi({ [stateRoute]: { status: 200, body: detail({ state: 'rejected' }) } });
		render(ProposalView, { proposal: detail() });
		await fireEvent.click(screen.getByRole('button', { name: 'Reject' }));
		expect(await bodyOf(seen[0])).toEqual({ state: 'rejected' });
		expect(await screen.findByRole('button', { name: 'Move back to Waiting' })).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Add to Plex' })).not.toBeInTheDocument();
	});

	it('offers Delete only on a rejected proposal, and asks once', async () => {
		const seen = stubApi({ 'DELETE /api/v1/proposals/p1': { status: 204 } });
		const ondelete = vi.fn();
		const { unmount } = render(ProposalView, { proposal: detail() });
		expect(screen.queryByRole('button', { name: 'Delete' })).not.toBeInTheDocument();
		unmount();

		render(ProposalView, { proposal: detail({ state: 'rejected' }), ondelete });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
		const dialog = await screen.findByRole('dialog', { name: 'Delete proposal?' });
		expect(dialog).toHaveTextContent(
			'Delete “Alien”? It goes away for good. Nothing in Plex changes.'
		);
		expect(seen).toHaveLength(0);
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));
		await vi.waitFor(() => expect(ondelete).toHaveBeenCalledWith('p1'));
		expect(seen.map((r) => r.method)).toEqual(['DELETE']);
	});

	it('keeps a proposal the API refused to delete', async () => {
		stubApi({
			'DELETE /api/v1/proposals/p1': { status: 409, body: { detail: 'Only a rejected proposal.' } },
			[getRoute]: { status: 200, body: detail({ state: 'staged' }) }
		});
		const ondelete = vi.fn();
		render(ProposalView, { proposal: detail({ state: 'rejected' }), ondelete });
		await fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
		const dialog = await screen.findByRole('dialog', { name: 'Delete proposal?' });
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));
		expect(await screen.findByRole('button', { name: 'Approve for later' })).toBeInTheDocument();
		expect(ondelete).not.toHaveBeenCalled();
	});

	it('shows why a move was refused and reloads the proposal', async () => {
		stubApi({
			[stateRoute]: { status: 409, body: { detail: 'The proposal changed; reload it.' } },
			[getRoute]: { status: 200, body: detail({ state: 'rejected' }) }
		});
		render(ProposalView, { proposal: detail() });
		await fireEvent.click(screen.getByRole('button', { name: 'Reject' }));
		expect(await screen.findByRole('button', { name: 'Move back to Waiting' })).toBeInTheDocument();
	});

	it("adds a playlist to the person's own Plex account, then links to it", async () => {
		const playlistUrl =
			'https://app.plex.tv/desktop/#!/server/pms-1/playlist?key=%2Fplaylists%2F9002';
		const seen = stubApi({
			[applyRoute]: started,
			[getRoute]: {
				status: 200,
				body: detail({
					target: 'playlist',
					state: 'applied',
					editable: false,
					plexUrl: playlistUrl
				})
			}
		});
		render(ProposalView, { proposal: detail({ target: 'playlist' }) });
		await fireEvent.click(addButton());
		const dialog = await screen.findByRole('dialog', { name: 'Add to Plex?' });
		expect(dialog).toHaveTextContent(
			'This creates your playlist “Alien” with 2 movies in your Plex account.'
		);
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Add it' }));

		const progress = await screen.findByRole('status', { name: 'Apply progress' });
		const stream = FakeEventSource.last!;
		stream.send('job', job({ status: 'running' }));
		await vi.waitFor(() => expect(progress).toHaveTextContent('Adding the playlist to Plex'));
		stream.send('job', job({ status: 'succeeded' }));
		expect(await screen.findByText('This playlist is in Plex.')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Open in Plex' })).toHaveAttribute('href', playlistUrl);
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1);
	});

	it('confirms first, so cancelling sends nothing', async () => {
		const seen = stubApi({});
		render(ProposalView, { proposal: detail() });
		await fireEvent.click(addButton());
		const dialog = await screen.findByRole('dialog', { name: 'Add to Plex?' });
		expect(dialog).toHaveTextContent('“Alien” with 2 movies');
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
		await vi.waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
		expect(seen).toHaveLength(0);
	});

	it('approves and applies a waiting proposal in one step, showing progress, then links to Plex', async () => {
		const seen = stubApi({
			[applyRoute]: started,
			[getRoute]: { status: 200, body: detail({ state: 'applied', editable: false, plexUrl }) }
		});
		render(ProposalView, { proposal: detail() });
		await confirmApply();

		const progress = await screen.findByRole('status', { name: 'Apply progress' });
		expect(progress).toHaveTextContent('Waiting to add it to Plex');
		expect(screen.getByRole('button', { name: 'Remove Alien' })).toBeDisabled();
		expect(screen.queryByRole('button', { name: 'Add to Plex' })).not.toBeInTheDocument();

		const stream = FakeEventSource.last!;
		stream.send('job', job({ id: 'other', status: 'succeeded' }));
		stream.send('job', job({ status: 'running', progressDone: 1, progressTotal: 2 }));
		await vi.waitFor(() => expect(progress).toHaveTextContent('Adding the collection to Plex'));
		expect(within(progress).getByRole('progressbar')).toHaveAttribute('value', '1');
		expect(seen.filter((r) => r.method === 'GET')).toHaveLength(0);

		stream.send('job', job({ status: 'succeeded', progressDone: 2, progressTotal: 2 }));
		const link = await screen.findByRole('link', { name: 'Open in Plex' });
		expect(link).toHaveAttribute('href', plexUrl);
		expect(stream.closed).toBe(true);
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1);
	});

	it('catches a job that ends before the apply request answers', async () => {
		let answer: (r: Reply) => void = () => {};
		stubApi({
			[applyRoute]: () => new Promise<Reply>((resolve) => (answer = resolve)),
			[getRoute]: { status: 200, body: detail({ state: 'applied', editable: false, plexUrl }) }
		});
		render(ProposalView, { proposal: detail({ state: 'approved' }) });
		await confirmApply();
		await vi.waitFor(() => expect(FakeEventSource.last).toBeDefined());
		FakeEventSource.last!.send('job', job({ status: 'succeeded' }));
		answer(started);
		expect(await screen.findByRole('link', { name: 'Open in Plex' })).toBeInTheDocument();
	});

	it('catches a job that ends before the event stream subscribes', async () => {
		// The stream connects while the apply request is in flight, after the
		// job already ended, so no job event ever arrives.
		let answer: (r: Reply) => void = () => {};
		stubApi({
			[applyRoute]: () => new Promise<Reply>((resolve) => (answer = resolve)),
			[getRoute]: { status: 200, body: detail({ state: 'applied', editable: false, plexUrl }) }
		});
		render(ProposalView, { proposal: detail({ state: 'approved' }) });
		await confirmApply();
		await vi.waitFor(() => expect(FakeEventSource.last).toBeDefined());
		FakeEventSource.last!.send('ready', {});
		answer(started);
		expect(await screen.findByRole('link', { name: 'Open in Plex' })).toBeInTheDocument();
	});

	it('says when Plex did not confirm the write', async () => {
		stubApi({
			[applyRoute]: started,
			[getRoute]: { status: 200, body: detail({ state: 'apply_uncertain', editable: false }) }
		});
		render(ProposalView, { proposal: detail({ state: 'approved' }) });
		await confirmApply();
		await screen.findByRole('status', { name: 'Apply progress' });
		FakeEventSource.last!.send('job', job({ status: 'failed', error: 'connection reset' }));
		const alert = await screen.findByRole('alert');
		expect(alert).toHaveTextContent('may or may not exist');
		expect(alert).toHaveTextContent('connection reset');
		expect(screen.queryByRole('button', { name: 'Add to Plex' })).not.toBeInTheDocument();
	});

	it('shows a failure and offers Add to Plex again when nothing was written', async () => {
		stubApi({
			[applyRoute]: started,
			[getRoute]: { status: 200, body: detail({ state: 'approved' }) }
		});
		render(ProposalView, { proposal: detail({ state: 'approved' }) });
		await confirmApply();
		await screen.findByRole('status', { name: 'Apply progress' });
		FakeEventSource.last!.send('job', job({ status: 'failed', error: 'server owner required' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('failed: server owner required');
		expect(addButton()).toBeEnabled();
	});

	it('does not claim nothing was written when adding movies to a collection fails', async () => {
		const addition = { outputId: 'o1', outputTitle: 'Space', state: 'approved' as const };
		stubApi({
			[applyRoute]: started,
			[getRoute]: { status: 200, body: detail(addition) }
		});
		render(ProposalView, { proposal: detail(addition) });
		await fireEvent.click(screen.getByRole('button', { name: 'Add to collection' }));
		const dialog = await screen.findByRole('dialog', { name: 'Add to Plex?' });
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Add it' }));
		await screen.findByRole('status', { name: 'Apply progress' });
		FakeEventSource.last!.send('job', job({ status: 'failed', error: 'connection reset' }));
		const alert = await screen.findByRole('alert');
		expect(alert).toHaveTextContent('failed: connection reset');
		expect(alert).toHaveTextContent(
			'Plex may already have some of the movies; adding again adds only the ones Space lacks.'
		);
		expect(alert).not.toHaveTextContent('Nothing was written');
		expect(screen.getByRole('button', { name: 'Add to collection' })).toBeEnabled();
	});

	it('does not show a failure when the job succeeded but the proposal did not read back', async () => {
		stubApi({
			[applyRoute]: started,
			[getRoute]: { status: 500, body: { title: 'Internal Server Error' } }
		});
		render(ProposalView, { proposal: detail({ state: 'approved' }) });
		await confirmApply();
		await screen.findByRole('status', { name: 'Apply progress' });
		FakeEventSource.last!.send('job', job({ status: 'succeeded' }));
		await vi.waitFor(() =>
			expect(screen.queryByRole('status', { name: 'Apply progress' })).not.toBeInTheDocument()
		);
		expect(screen.queryByRole('alert')).not.toBeInTheDocument();
		expect(toasts.map((t) => [t.message, t.tone])).toEqual([
			['Added to Plex. Reload the page to see it.', 'success']
		]);
	});

	it('shows the reason when adding is refused', async () => {
		stubApi({
			[applyRoute]: { status: 409, body: { detail: 'proposal is not approved' } },
			[getRoute]: { status: 200, body: detail({ state: 'staged' }) }
		});
		render(ProposalView, { proposal: detail({ state: 'approved' }) });
		await confirmApply();
		await vi.waitFor(() =>
			expect(screen.getByRole('button', { name: 'Approve for later' })).toBeInTheDocument()
		);
		expect(FakeEventSource.last!.closed).toBe(true);
	});

	it('follows an apply already under way and checks again after a reconnect', async () => {
		stubApi({
			[getRoute]: { status: 200, body: detail({ state: 'applied', editable: false, plexUrl }) }
		});
		render(ProposalView, { proposal: detail({ state: 'applying', editable: false }) });
		expect(screen.getByRole('status', { name: 'Apply progress' })).toBeInTheDocument();
		FakeEventSource.last!.send('ready', {});
		expect(await screen.findByRole('link', { name: 'Open in Plex' })).toHaveAttribute(
			'href',
			plexUrl
		);
	});

	it("does not take another proposal's apply job for the one it follows", async () => {
		stubApi({
			[getRoute]: [
				{ status: 200, body: detail({ state: 'applying', editable: false }) },
				{ status: 200, body: detail({ state: 'applied', editable: false, plexUrl }) }
			]
		});
		render(ProposalView, { proposal: detail({ state: 'applying', editable: false }) });
		const stream = FakeEventSource.last!;
		stream.send('job', job({ id: 'other', status: 'succeeded' }));
		await vi.waitFor(() => expect(globalThis.fetch).toHaveBeenCalledTimes(1));
		expect(screen.getByRole('status', { name: 'Apply progress' })).toBeInTheDocument();
		expect(screen.queryByRole('alert')).not.toBeInTheDocument();
		expect(stream.closed).toBe(false);

		stream.send('job', job({ id: 'mine', status: 'succeeded' }));
		expect(await screen.findByRole('link', { name: 'Open in Plex' })).toHaveAttribute(
			'href',
			plexUrl
		);
	});

	it('links an applied proposal to Plex', () => {
		stubApi({});
		render(ProposalView, { proposal: detail({ state: 'applied', editable: false, plexUrl }) });
		expect(screen.getByRole('link', { name: 'Open in Plex' })).toHaveAttribute('href', plexUrl);
		expect(screen.getByRole('link', { name: 'Open in Plex' })).toHaveAttribute('target', '_blank');
	});

	it('words an addition as adding to its collection', async () => {
		const addition = { outputId: 'o1', outputTitle: 'Space' };
		stubApi({ [applyRoute]: started });
		render(ProposalView, { proposal: detail(addition) });
		await fireEvent.click(screen.getByRole('button', { name: 'Add to collection' }));
		const dialog = await screen.findByRole('dialog', { name: 'Add to Plex?' });
		expect(dialog).toHaveTextContent('This adds 2 movies to the collection “Space” in Plex.');
	});

	it('says the movies of an applied addition are in the collection', () => {
		stubApi({});
		const addition = { outputId: 'o1', outputTitle: 'Space', state: 'applied' as const };
		render(ProposalView, { proposal: detail({ ...addition, editable: false, plexUrl }) });
		expect(screen.getByText('These movies are in Space in Plex.')).toBeInTheDocument();
	});
});
