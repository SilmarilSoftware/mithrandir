import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { goto } from '$app/navigation';
import { stubApi } from '#lib/testing/fetch.ts';
import DraftCard from './DraftCard.svelte';
import type { ChatDraft } from './draft';

const draft = (over: Partial<ChatDraft> = {}, target = 'collection'): ChatDraft => ({
	id: 'd1',
	messageId: 'm2',
	createdAt: '2026-11-26T07:00:00Z',
	draft: {
		title: 'Heist Night',
		type: 'genre',
		target,
		explanation: 'Crews, vaults and one last job.',
		items: ['i1', 'i2', 'i3']
	},
	items: [
		{ id: 'i1', title: 'Rififi', year: 1955 },
		{ id: 'i2', title: 'Heat', year: 1995 }
	],
	...over
});

vi.mock('$app/navigation', () => ({ goto: vi.fn() }));

afterEach(() => {
	vi.unstubAllGlobals();
	vi.mocked(goto).mockClear();
});

describe('DraftCard', () => {
	it('shows the title, target, posters, explanation and movies that are gone', () => {
		render(DraftCard, { draft: draft(), onstaged: () => {} });
		const card = screen.getByRole('article', { name: 'Draft: Heist Night' });
		expect(within(card).getByText('Draft collection')).toBeInTheDocument();
		expect(within(card).getByRole('heading', { name: 'Heist Night' })).toBeInTheDocument();
		expect(card).toHaveTextContent('Crews, vaults and one last job. 3 movies.');
		const items = within(card).getByRole('list', { name: 'Items' });
		const films = within(items).getAllByRole('listitem');
		expect(films).toHaveLength(2);
		expect(within(films[0]).getByText('Rififi (1955)')).toBeInTheDocument();
		expect(within(films[1]).getByText('Heat (1995)')).toBeInTheDocument();
		expect(films[0].querySelector('img')).toHaveAttribute('src', '/api/v1/items/i1/poster?w=160');
		expect(card).toHaveTextContent('1 movie is no longer in the library.');
		expect(within(card).getByRole('button', { name: 'Send to review' })).toBeEnabled();
		expect(within(card).getByRole('button', { name: 'Edit' })).toBeEnabled();
	});

	it('links available titles to their library without staging the draft', () => {
		const onstaged = vi.fn();
		render(DraftCard, { draft: draft(), libraryId: 'l7', onstaged });
		const film = screen.getByRole('link', { name: 'Rififi (1955)' });
		expect(film).toHaveAttribute('href', '/libraries/l7/items/i1');
		expect(film.querySelector('img')).toBeInTheDocument();
		expect(screen.getByText('You confirm changes in Review.')).toBeVisible();
		expect(onstaged).not.toHaveBeenCalled();
	});

	it('offers paging only when more posters are out of view', async () => {
		render(DraftCard, { draft: draft(), onstaged: () => {} });
		const rail = screen.getByRole('list', { name: 'Items' });
		expect(within(rail).queryByRole('link')).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Next movies' })).not.toBeInTheDocument();
		Object.defineProperties(rail, {
			clientWidth: { value: 100 },
			scrollWidth: { value: 200 },
			scrollBy: { value: vi.fn() }
		});
		await fireEvent.scroll(rail);
		const next = screen.getByRole('button', { name: 'Next movies' });
		const previous = screen.getByRole('button', { name: 'Previous movies' });
		expect(previous).toBeDisabled();
		await fireEvent.click(next);
		expect(rail.scrollBy).toHaveBeenCalledWith({ left: 100 });
		rail.scrollLeft = 100;
		await fireEvent.scroll(rail);
		expect(previous).toBeEnabled();
		expect(next).toBeDisabled();
		await fireEvent.click(previous);
		expect(rail.scrollBy).toHaveBeenCalledWith({ left: -100 });
	});

	it('counts the shows of a TV library’s draft', () => {
		render(DraftCard, { draft: draft(), mediaType: 'show', onstaged: () => {} });
		const card = screen.getByRole('article', { name: 'Draft: Heist Night' });
		expect(card).toHaveTextContent('Crews, vaults and one last job. 3 shows.');
		expect(card).toHaveTextContent('1 show is no longer in the library.');
	});

	it('sends the draft to review and hands back the proposal', async () => {
		const seen = stubApi({
			'POST /api/v1/chat-drafts/d1/stage': { status: 201, body: { id: 'p9' } }
		});
		const onstaged = vi.fn();
		render(DraftCard, { draft: draft(), onstaged });
		await fireEvent.click(screen.getByRole('button', { name: 'Send to review' }));
		await vi.waitFor(() => expect(onstaged).toHaveBeenCalledWith('p9'));
		expect(seen).toHaveLength(1);
		expect(goto).not.toHaveBeenCalled();
	});

	it('edits the draft by sending it to review and opening it there', async () => {
		stubApi({ 'POST /api/v1/chat-drafts/d1/stage': { status: 201, body: { id: 'p9' } } });
		const onstaged = vi.fn();
		render(DraftCard, { draft: draft(), onstaged });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
		await vi.waitFor(() => expect(goto).toHaveBeenCalledWith('/review/p9'));
		expect(onstaged).toHaveBeenCalledWith('p9');
	});

	it('shows a draft in review with a link to its proposal instead of the buttons', () => {
		render(DraftCard, { draft: draft({ proposalId: 'p9' }), onstaged: () => {} });
		expect(screen.queryByRole('button', { name: 'Send to review' })).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
		expect(screen.getByText('In review')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Open in Review' })).toHaveAttribute(
			'href',
			'/review/p9'
		);
	});

	it('says a revised draft was replaced and offers no buttons', () => {
		render(DraftCard, { draft: draft({ replaced: true }), onstaged: () => {} });
		expect(screen.getByText('Replaced by a newer version below')).toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Send to review' })).not.toBeInTheDocument();
		expect(screen.queryByRole('button', { name: 'Edit' })).not.toBeInTheDocument();
	});

	it('says when its proposal was deleted and offers to send it again', () => {
		render(DraftCard, { draft: draft({ proposalDeleted: true }), onstaged: () => {} });
		expect(
			screen.getByText('Its proposal was deleted from Review. You can send it again.')
		).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Send to review' })).toBeEnabled();
		expect(screen.queryByRole('link', { name: 'Open in Review' })).not.toBeInTheDocument();
	});

	it('says in words why a collection cannot be staged by someone who is not the owner', async () => {
		stubApi({
			'POST /api/v1/chat-drafts/d1/stage': { status: 404, body: { detail: 'no such draft' } }
		});
		const onstaged = vi.fn();
		render(DraftCard, { draft: draft(), onstaged });
		await fireEvent.click(screen.getByRole('button', { name: 'Send to review' }));
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'Only the server owner can stage a collection.'
		);
		expect(onstaged).not.toHaveBeenCalled();
	});

	it('shows the server reason when an item left the library', async () => {
		stubApi({
			'POST /api/v1/chat-drafts/d1/stage': {
				status: 422,
				body: { detail: 'an item of this draft is no longer in the library' }
			}
		});
		render(DraftCard, { draft: draft({}, 'playlist'), onstaged: () => {} });
		await fireEvent.click(screen.getByRole('button', { name: 'Send to review' }));
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'an item of this draft is no longer in the library'
		);
		expect(screen.getByRole('button', { name: 'Send to review' })).toBeEnabled();
	});

	it('heads a draft that adds to an existing collection with that collection', () => {
		const addition = draft({
			draft: {
				title: 'Add 2 movies to Heists',
				type: 'plex_collection',
				target: 'collection',
				outputId: 'o1',
				collection: 'Heists',
				items: ['i1', 'i2']
			}
		});
		render(DraftCard, { draft: addition, onstaged: () => {} });
		const card = screen.getByRole('article', { name: 'Draft: Add 2 movies to Heists' });
		expect(within(card).getByText('Add to Heists')).toBeInTheDocument();
		expect(within(card).queryByText('Draft collection')).not.toBeInTheDocument();
		expect(within(card).getByRole('button', { name: 'Send to review' })).toBeEnabled();
	});
});
