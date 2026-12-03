import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { components } from '$lib/api/schema';
import { SetupFlow } from '$lib/onboarding/flow.svelte';
import { stubApi, type Reply } from '$lib/testing/fetch';
import AdoptStep from './AdoptStep.svelte';

type Adoptable = components['schemas']['LibraryAdoptable'];

const library = (id: string, title: string, enabled = true) => ({
	id,
	connectionId: 'c1',
	serverName: 'Basement',
	title,
	mediaType: 'movie',
	enabled,
	itemCount: 20,
	syncedAt: '2026-11-30T02:00:00Z' as string | null,
	syncState: 'synced' as const
});
const status = (lib: ReturnType<typeof library>) => ({
	...lib,
	index: { state: 'ready' as const, itemsEmbedded: 20, itemsTotal: 20 },
	jobs: [],
	stagedProposals: 0
});
const row = (
	libraryId: string,
	libraryTitle: string,
	kind: 'collection' | 'playlist',
	ratingKey: string,
	title: string
): Adoptable => ({
	libraryId,
	libraryTitle,
	kind,
	ratingKey,
	title,
	itemCount: 3,
	posters: [{ id: `i${ratingKey}`, title: 'The General' }]
});
const westerns = row('l1', 'Movies', 'collection', '70', 'Westerns');
const keaton = row('l1', 'Movies', 'collection', '71', 'Keaton');
const friday = row('l2', 'Anime', 'playlist', '80', 'Friday');
const hidden = row('l3', 'Off', 'collection', '90', 'In a library that is off');
const listed = (...rows: Adoptable[]): Reply => ({ status: 200, body: { adoptable: rows } });

const movies = library('l1', 'Movies');
const anime = library('l2', 'Anime');
const off = library('l3', 'Off', false);

function renderStep(adoptable: Adoptable[] | null, synced = true) {
	const libs = [movies, anime, off].map((l) => (synced ? l : { ...l, syncedAt: null }));
	const flow = new SetupFlow({
		servers: [{ machineIdentifier: 'pms-1', name: 'Basement', role: 'owner', connectionId: 'c1' }],
		serverFailure: '',
		libraries: libs,
		syncs: [],
		home: libs.filter((l) => l.enabled).map(status),
		models: null,
		adoptable
	});
	const oncontinue = vi.fn();
	render(AdoptStep, { flow, oncontinue });
	return { flow, oncontinue };
}

const box = (name: string) => screen.getByRole('checkbox', { name });
const adopted = (seen: Request[]) =>
	seen.filter((r) => r.method === 'POST').map((r) => new URL(r.url, 'http://localhost').pathname);

afterEach(() => vi.unstubAllGlobals());

describe('AdoptStep', () => {
	it('lists what was made in Plex in the libraries that are on, grouped by library, all selected', async () => {
		stubApi({ 'GET /api/v1/outputs/adoptable': listed(westerns, keaton, friday, hidden) });
		renderStep([westerns, keaton, friday, hidden]);

		const inMovies = within(screen.getByRole('list', { name: 'Movies' }));
		expect(inMovies.getAllByRole('listitem').map((li) => li.getAttribute('aria-label'))).toEqual([
			'Westerns',
			'Keaton'
		]);
		expect(inMovies.getByRole('listitem', { name: 'Westerns' })).toHaveTextContent(
			'Collection · 3 films'
		);
		expect(
			within(screen.getByRole('list', { name: 'Anime' })).getByRole('listitem', { name: 'Friday' })
		).toHaveTextContent('Playlist · 3 films');
		expect(screen.queryByText('In a library that is off')).toBeNull();
		for (const name of ['Westerns', 'Keaton', 'Friday']) expect(box(name)).toBeChecked();
		expect(
			screen.getByRole('button', { name: 'Adopt 2 collections and 1 playlist' })
		).toBeEnabled();
		expect(screen.getByRole('link', { name: 'Collections › Made in Plex' })).toHaveAttribute(
			'href',
			'/collections'
		);
	});

	it('selects none and all', async () => {
		stubApi({ 'GET /api/v1/outputs/adoptable': listed(westerns, keaton, friday) });
		renderStep([westerns, keaton, friday]);

		await fireEvent.click(screen.getByRole('button', { name: 'Select none' }));
		for (const name of ['Westerns', 'Keaton', 'Friday']) expect(box(name)).not.toBeChecked();
		expect(screen.getByRole('button', { name: /^Adopt/ })).toBeDisabled();

		await fireEvent.click(box('Friday'));
		expect(screen.getByRole('button', { name: 'Adopt 1 playlist' })).toBeEnabled();

		await fireEvent.click(screen.getByRole('button', { name: 'Select all' }));
		for (const name of ['Westerns', 'Keaton', 'Friday']) expect(box(name)).toBeChecked();
	});

	it('adopts the selected ones, each in its library, and moves on', async () => {
		const seen = stubApi({
			'GET /api/v1/outputs/adoptable': [listed(westerns, keaton, friday), listed(keaton)],
			'POST /api/v1/libraries/l1/outputs': { status: 201, body: { id: 'o1' } },
			'POST /api/v1/libraries/l2/outputs': { status: 201, body: { id: 'o2' } }
		});
		const { flow, oncontinue } = renderStep([westerns, keaton, friday]);
		await waitFor(() => expect(seen).toHaveLength(1));

		await fireEvent.click(box('Keaton'));
		await fireEvent.click(
			screen.getByRole('button', { name: 'Adopt 1 collection and 1 playlist' })
		);

		await waitFor(() => expect(oncontinue).toHaveBeenCalledOnce());
		expect(adopted(seen)).toEqual(['/api/v1/libraries/l1/outputs', '/api/v1/libraries/l2/outputs']);
		const bodies = await Promise.all(seen.filter((r) => r.method === 'POST').map((r) => r.json()));
		expect(bodies).toEqual([
			{ kind: 'collection', ratingKey: '70' },
			{ kind: 'playlist', ratingKey: '80' }
		]);
		// The list is read again: only what was left out is still there.
		expect(screen.getByRole('listitem', { name: 'Keaton' })).toBeInTheDocument();
		expect(screen.queryByRole('listitem', { name: 'Westerns' })).toBeNull();
		expect(flow.done('adopt')).toBe(true);
	});

	it('says why one failed, adopts the rest, and stays open', async () => {
		const seen = stubApi({
			'GET /api/v1/outputs/adoptable': [listed(westerns, keaton), listed(keaton)],
			'POST /api/v1/libraries/l1/outputs': async (r: Request) =>
				((await r.json()) as { ratingKey: string }).ratingKey === '71'
					? { status: 422, body: { detail: 'Keaton holds something that is not a film.' } }
					: { status: 201, body: { id: 'o1' } }
		});
		const { oncontinue } = renderStep([westerns, keaton]);

		await fireEvent.click(screen.getByRole('button', { name: 'Adopt 2 collections' }));

		const failed = await screen.findByRole('listitem', { name: 'Keaton' });
		await waitFor(() =>
			expect(failed).toHaveTextContent('Keaton holds something that is not a film.')
		);
		expect(screen.getByRole('alert')).toHaveTextContent('1 could not be adopted');
		expect(screen.queryByRole('listitem', { name: 'Westerns' })).toBeNull();
		expect(adopted(seen)).toHaveLength(2);
		expect(oncontinue).not.toHaveBeenCalled();
		// Having tried, the user moves on with Continue.
		await fireEvent.click(screen.getByRole('button', { name: 'Continue' }));
		expect(oncontinue).toHaveBeenCalledOnce();
	});

	it('skips without adopting anything, and the step is done', async () => {
		const seen = stubApi({ 'GET /api/v1/outputs/adoptable': listed(westerns) });
		const { flow, oncontinue } = renderStep([westerns]);
		expect(flow.done('adopt')).toBe(false);

		await fireEvent.click(screen.getByRole('button', { name: 'Skip' }));

		expect(oncontinue).toHaveBeenCalledOnce();
		expect(adopted(seen)).toEqual([]);
		expect(flow.done('adopt')).toBe(true);
	});

	it('says so when there is nothing to adopt, or the libraries have not synced yet', async () => {
		stubApi({ 'GET /api/v1/outputs/adoptable': listed() });
		const { flow } = renderStep([]);
		expect(
			await screen.findByText(/no collections or playlists in Plex to adopt/)
		).toBeInTheDocument();
		expect(flow.done('adopt')).toBe(true);
		expect(screen.getByRole('button', { name: 'Continue' })).toBeEnabled();
	});

	it('shows it is looking while the list is read, then the list', async () => {
		let answer: ((r: Reply) => void) | undefined;
		stubApi({
			'GET /api/v1/outputs/adoptable': () => new Promise<Reply>((r) => (answer = r))
		});
		renderStep(null);
		await waitFor(() => expect(answer).toBeDefined());

		expect(screen.getByRole('status')).toHaveTextContent(
			'Looking for your collections and playlists in Plex…'
		);
		expect(screen.queryByText(/no collections or playlists/)).toBeNull();
		expect(screen.getByRole('button', { name: 'Continue' })).toBeEnabled();

		answer!(listed(westerns));
		expect(await screen.findByRole('listitem', { name: 'Westerns' })).toBeInTheDocument();
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('looks rather than saying there is nothing while First look finishing reads the list again', async () => {
		let answer: ((r: Reply) => void) | undefined;
		stubApi({
			'GET /api/v1/outputs/adoptable': () => new Promise<Reply>((r) => (answer = r))
		});
		// Read before the libraries synced: nothing yet.
		renderStep([]);
		await waitFor(() => expect(answer).toBeDefined());

		expect(screen.getByRole('status')).toHaveTextContent('Looking for your collections');
		expect(screen.queryByText(/no collections or playlists/)).toBeNull();

		answer!(listed(friday));
		expect(await screen.findByRole('listitem', { name: 'Friday' })).toBeInTheDocument();
	});

	it('looks again after Try again', async () => {
		let answer: ((r: Reply) => void) | undefined;
		stubApi({
			'GET /api/v1/outputs/adoptable': { status: 500, body: { detail: 'Plex did not answer.' } }
		});
		const { flow } = renderStep(null);
		await screen.findByText('Plex did not answer.');

		stubApi({
			'GET /api/v1/outputs/adoptable': () => new Promise<Reply>((r) => (answer = r))
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
		await waitFor(() => expect(answer).toBeDefined());
		expect(screen.getByRole('status')).toHaveTextContent('Looking for your collections');
		expect(screen.queryByRole('alert')).toBeNull();

		answer!(listed(keaton));
		expect(await screen.findByRole('listitem', { name: 'Keaton' })).toBeInTheDocument();
		expect(flow.adoptableFailure).toBe('');
	});

	it('shows which one it is adopting and how far along it is', async () => {
		const answers: ((r: Reply) => void)[] = [];
		stubApi({
			'GET /api/v1/outputs/adoptable': [listed(westerns, keaton), listed()],
			'POST /api/v1/libraries/l1/outputs': () => new Promise<Reply>((r) => answers.push(r))
		});
		const { oncontinue } = renderStep([westerns, keaton]);

		await fireEvent.click(screen.getByRole('button', { name: 'Adopt 2 collections' }));

		await waitFor(() => expect(answers).toHaveLength(1));
		expect(screen.getByRole('status')).toHaveTextContent('Adopting “Westerns” (1 of 2)…');
		expect(screen.getByRole('progressbar', { name: 'Adopting' })).toHaveAttribute(
			'aria-valuenow',
			'0'
		);
		expect(screen.getByRole('button', { name: 'Adopting…' })).toBeDisabled();

		answers[0]({ status: 201, body: { id: 'o1' } });
		await waitFor(() => expect(answers).toHaveLength(2));
		expect(screen.getByRole('status')).toHaveTextContent('Adopting “Keaton” (2 of 2)…');
		expect(screen.getByRole('progressbar', { name: 'Adopting' })).toHaveAttribute(
			'aria-valuenow',
			'1'
		);

		answers[1]({ status: 201, body: { id: 'o2' } });
		await waitFor(() => expect(oncontinue).toHaveBeenCalledOnce());
		expect(screen.queryByRole('progressbar')).toBeNull();
	});

	it('waits for the libraries to sync', async () => {
		stubApi({ 'GET /api/v1/outputs/adoptable': listed() });
		const { flow } = renderStep([], false);
		expect(await screen.findByText(/once your libraries have synced/)).toBeInTheDocument();
		expect(flow.done('adopt')).toBe(false);
	});
});
