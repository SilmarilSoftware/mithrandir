import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import type { Job } from '#lib/events.ts';
import type { OutputDetail } from '#lib/outputs/drift.ts';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import OutputHero from './OutputHero.svelte';

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

const now = () => new Date('2026-11-27T12:00:00Z');
const film = (id: string, title: string) => ({ id, title, year: 1924 });
const detail = (over: Partial<OutputDetail> = {}): OutputDetail => ({
	id: 'o1',
	libraryId: 'l1',
	libraryTitle: 'Movies',
	mediaType: 'movie',
	kind: 'collection',
	title: 'Keaton at His Best',
	itemCount: 2,
	posters: [
		{ id: 'i1', title: 'Sherlock Jr.' },
		{ id: 'i2', title: 'The General' }
	],
	items: [film('i1', 'Sherlock Jr.'), film('i2', 'The General')],
	lastSyncedAt: '2026-11-25T12:00:00Z',
	createdAt: '2026-11-25T12:00:00Z',
	plexUrl: 'https://app.plex.tv/desktop/#!/server/m/details?key=%2Flibrary%2Fmetadata%2F9',
	proposalId: 'p1',
	autoApply: false,
	autoApplySetAt: null,
	drift: { status: 'in_sync', checkedAt: '2026-11-27T11:55:00Z', inPlexOnly: [], notInPlex: [] },
	...over
});
const job = (type: string, over: Partial<Job> = {}): Job => ({
	id: 'j1',
	type,
	status: 'queued',
	attempts: 0,
	progressDone: 0,
	progressTotal: 0,
	...over
});
const props = (over: Partial<OutputDetail> = {}) => ({
	output: detail(over),
	now,
	onsaved: vi.fn(),
	ondeleted: vi.fn()
});

beforeEach(() => {
	FakeEventSource.last = undefined;
	vi.stubGlobal('EventSource', FakeEventSource);
});
afterEach(() => {
	vi.unstubAllGlobals();
	vi.mocked(goto).mockClear();
});

async function more() {
	await fireEvent.click(screen.getByRole('button', { name: 'More actions' }));
	return within(screen.getByRole('group', { name: 'More actions' }));
}

describe('OutputHero', () => {
	it('names the kind, library, title, movies and when it was added', () => {
		render(OutputHero, props());
		const hero = within(screen.getByRole('region', { name: 'Keaton at His Best' }));
		expect(hero.getByRole('heading', { name: 'Keaton at His Best' })).toBeInTheDocument();
		expect(hero.getByText('Collection · Movies')).toBeInTheDocument();
		expect(hero.getByRole('img', { name: 'Sherlock Jr. and The General' })).toBeInTheDocument();
		expect(hero.getByText(/^2 movies/).closest('p')).toHaveTextContent(
			/2 movies · added to Plex 2 days ago · in step with Plex/
		);
		expect(hero.getByRole('link', { name: 'Open in Plex' })).toHaveAttribute(
			'href',
			detail().plexUrl
		);
	});

	it.each([
		['in_sync', 'in step with Plex', 'text-success'],
		['drifted', 'changed in Plex', 'text-danger'],
		['missing', 'missing from Plex', 'text-danger'],
		['unknown', 'not checked yet', 'text-muted-fg']
	] as const)('colours the drift note when %s', (status, words, tone) => {
		render(
			OutputHero,
			props({ drift: { status, checkedAt: null, inPlexOnly: [], notInPlex: [] } })
		);
		expect(screen.getByText(words)).toHaveClass(tone);
	});

	it('leaves out when it was added before Mithrandir wrote it', () => {
		render(OutputHero, props({ lastSyncedAt: null }));
		expect(screen.getByText(/^2 movies/).closest('p')).not.toHaveTextContent(/added to Plex/);
	});

	it('has the auto-apply row on a collection only', () => {
		const { unmount } = render(OutputHero, props());
		expect(
			screen.getByRole('switch', { name: 'Add new movies that fit automatically' })
		).toBeInTheDocument();
		unmount();
		render(
			OutputHero,
			props({
				kind: 'playlist',
				drift: { status: 'unknown', checkedAt: null, inPlexOnly: [], notInPlex: [] }
			})
		);
		expect(screen.getByText('Playlist · Movies')).toBeInTheDocument();
		expect(screen.getByText('not checked yet')).toBeInTheDocument();
		expect(screen.queryByRole('switch')).not.toBeInTheDocument();
	});

	it.each([
		['with movies', {}],
		['with no movies', { items: [], itemCount: 0, posters: [] }]
	])('chats about the collection itself in a new chat in the library, %s', async (_, over) => {
		const seen = stubApi({
			'POST /api/v1/libraries/l1/conversations': { status: 201, body: { id: 'c9' } }
		});
		render(OutputHero, props(over));
		await fireEvent.click(screen.getByRole('button', { name: 'Chat about it' }));
		await vi.waitFor(() =>
			expect(goto).toHaveBeenCalledWith(
				`/chat/c9?prompt=${encodeURIComponent('More movies that fit “Keaton at His Best”')}`
			)
		);
		expect(await seen[0].json()).toEqual({ seedOutputId: 'o1' });
	});

	it('says why a chat could not start', async () => {
		stubApi({
			'POST /api/v1/libraries/l1/conversations': { status: 502, body: { detail: 'Plex is down' } }
		});
		render(OutputHero, props());
		await fireEvent.click(screen.getByRole('button', { name: 'Chat about it' }));
		expect(await screen.findByRole('alert')).toHaveTextContent('Plex is down');
		expect(goto).not.toHaveBeenCalled();
	});

	it('syncs from Plex from the More menu at once', async () => {
		const seen = stubApi({
			'POST /api/v1/outputs/o1/pull': {
				status: 202,
				body: { job: job('output.pull'), started: true }
			}
		});
		const p = props();
		render(OutputHero, p);
		const menu = await more();
		expect(menu.getByRole('button', { name: /^Sync from Plex/ })).toHaveTextContent(
			'Keep the movies the collection has in Plex now'
		);
		await fireEvent.click(menu.getByRole('button', { name: /^Sync from Plex/ }));
		expect(screen.queryByRole('group', { name: 'More actions' })).not.toBeInTheDocument();
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1));
		await vi.waitFor(() =>
			expect(screen.getByText('Waiting to sync from Plex…')).toBeInTheDocument()
		);
		// Neither direction starts while one runs.
		const again = await more();
		expect(again.getByRole('button', { name: /^Sync from Plex/ })).toBeDisabled();
		expect(again.getByRole('button', { name: /^Sync to Plex/ })).toBeDisabled();
		FakeEventSource.last!.send('job', job('output.pull', { status: 'succeeded' }));
		await vi.waitFor(() => expect(p.onsaved).toHaveBeenCalledOnce());
	});

	it('syncs to Plex from the More menu after the confirm dialog', async () => {
		const seen = stubApi({
			'POST /api/v1/outputs/o1/resync': {
				status: 202,
				body: { job: job('output.resync'), started: true }
			}
		});
		const p = props();
		render(OutputHero, p);
		const menu = await more();
		expect(menu.getByRole('button', { name: /^Sync to Plex/ })).toHaveTextContent(
			"Make Plex match Mithrandir's movies"
		);
		await fireEvent.click(menu.getByRole('button', { name: /^Sync to Plex/ }));
		const dialog = within(await screen.findByRole('dialog'));
		expect(seen).toHaveLength(0);
		await fireEvent.click(dialog.getByRole('button', { name: 'Sync to Plex' }));
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1));
		FakeEventSource.last!.send('job', job('output.resync', { status: 'succeeded' }));
		await vi.waitFor(() => expect(p.onsaved).toHaveBeenCalledOnce());
	});

	it('deletes from the More menu after the confirm dialog', async () => {
		const seen = stubApi({
			'DELETE /api/v1/outputs/o1': {
				status: 202,
				body: { job: job('output.delete'), started: true }
			}
		});
		const p = props();
		render(OutputHero, p);
		const menu = await more();
		await fireEvent.click(menu.getByRole('button', { name: 'Delete collection' }));
		const dialog = within(await screen.findByRole('dialog'));
		expect(dialog.getByText('Delete “Keaton at His Best” from Plex?')).toBeInTheDocument();
		expect(seen).toHaveLength(0);
		await fireEvent.click(dialog.getByRole('button', { name: 'Delete' }));
		await FakeEventSource.connect();
		await vi.waitFor(() => expect(seen.filter((r) => r.method === 'DELETE')).toHaveLength(1));
		await vi.waitFor(() =>
			expect(screen.getByText('Waiting to delete it from Plex…')).toBeInTheDocument()
		);
		FakeEventSource.last!.send('job', job('output.delete', { status: 'succeeded' }));
		await vi.waitFor(() => expect(p.ondeleted).toHaveBeenCalledOnce());
	});

	it('closes the More menu on Escape', async () => {
		render(OutputHero, props());
		await more();
		await fireEvent.keyDown(window, { key: 'Escape' });
		expect(screen.queryByRole('group', { name: 'More actions' })).not.toBeInTheDocument();
	});
});
