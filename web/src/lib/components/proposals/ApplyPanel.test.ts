import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Job } from '$lib/events';
import { FakeEventSource } from '$lib/testing/eventsource';
import { stubApi, type Reply } from '$lib/testing/fetch';
import ProposalView from './ProposalView.svelte';
import { detail } from './fixtures';

const applyRoute = 'POST /api/v1/proposals/p1/apply';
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
const started: Reply = { status: 202, body: { job: job(), started: true } };

beforeEach(() => {
	FakeEventSource.last = undefined;
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => vi.unstubAllGlobals());

async function confirmApply() {
	await fireEvent.click(screen.getByRole('button', { name: 'Apply to Plex' }));
	const dialog = await screen.findByRole('dialog', { name: 'Apply to Plex?' });
	await fireEvent.click(within(dialog).getByRole('button', { name: 'Apply' }));
}

describe('Apply from the proposal page', () => {
	it('is offered only on approved collection proposals', () => {
		stubApi({});
		const { unmount } = render(ProposalView, { proposal: detail() });
		expect(screen.queryByRole('button', { name: 'Apply to Plex' })).not.toBeInTheDocument();
		unmount();

		render(ProposalView, { proposal: detail({ state: 'approved', target: 'playlist' }) });
		expect(screen.queryByRole('button', { name: 'Apply to Plex' })).not.toBeInTheDocument();
	});

	it('confirms first, so cancelling sends nothing', async () => {
		const seen = stubApi({});
		render(ProposalView, { proposal: detail({ state: 'approved' }) });
		await fireEvent.click(screen.getByRole('button', { name: 'Apply to Plex' }));
		const dialog = await screen.findByRole('dialog', { name: 'Apply to Plex?' });
		expect(dialog).toHaveTextContent('“Alien” with 2 titles');
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
		await vi.waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
		expect(seen).toHaveLength(0);
	});

	it('shows progress over the event stream, then links to the collection in Plex', async () => {
		const seen = stubApi({
			[applyRoute]: started,
			[getRoute]: { status: 200, body: detail({ state: 'applied', editable: false, plexUrl }) }
		});
		render(ProposalView, { proposal: detail({ state: 'approved' }) });
		await confirmApply();

		const progress = await screen.findByRole('status', { name: 'Apply progress' });
		expect(progress).toHaveTextContent('Waiting to apply');
		expect(screen.getByRole('button', { name: 'Re-stage' })).toBeDisabled();
		expect(screen.queryByRole('button', { name: 'Apply to Plex' })).not.toBeInTheDocument();

		const stream = FakeEventSource.last!;
		stream.send('job', job({ id: 'other', status: 'succeeded' }));
		stream.send('job', job({ status: 'running', progressDone: 1, progressTotal: 2 }));
		await vi.waitFor(() => expect(progress).toHaveTextContent('Creating the collection'));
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
		expect(screen.queryByRole('button', { name: 'Apply to Plex' })).not.toBeInTheDocument();
	});

	it('shows a failure and offers Apply again when nothing was written', async () => {
		stubApi({
			[applyRoute]: started,
			[getRoute]: { status: 200, body: detail({ state: 'approved' }) }
		});
		render(ProposalView, { proposal: detail({ state: 'approved' }) });
		await confirmApply();
		await screen.findByRole('status', { name: 'Apply progress' });
		FakeEventSource.last!.send('job', job({ status: 'failed', error: 'server owner required' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('failed: server owner required');
		expect(screen.getByRole('button', { name: 'Apply to Plex' })).toBeEnabled();
	});

	it('shows the reason when the apply is refused', async () => {
		stubApi({
			[applyRoute]: { status: 409, body: { detail: 'proposal is not approved' } },
			[getRoute]: { status: 200, body: detail({ state: 'staged' }) }
		});
		render(ProposalView, { proposal: detail({ state: 'approved' }) });
		await confirmApply();
		await vi.waitFor(() =>
			expect(screen.getByRole('button', { name: 'Approve' })).toBeInTheDocument()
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
});
