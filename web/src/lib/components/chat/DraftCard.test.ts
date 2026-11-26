import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { stubApi } from '$lib/testing/fetch';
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

afterEach(() => vi.unstubAllGlobals());

describe('DraftCard', () => {
	it('shows the title, type, items, explanation and items that are gone', () => {
		render(DraftCard, { draft: draft(), onstaged: () => {} });
		const card = screen.getByRole('article', { name: 'Draft: Heist Night' });
		expect(within(card).getByText('collection')).toBeInTheDocument();
		expect(within(card).getByText('genre')).toBeInTheDocument();
		expect(within(card).getByText('Crews, vaults and one last job.')).toBeInTheDocument();
		const items = within(card).getByRole('list', { name: 'Items' });
		expect(
			within(items)
				.getAllByRole('listitem')
				.map((li) => li.textContent)
		).toEqual(['Rififi (1955)', 'Heat (1995)']);
		expect(card).toHaveTextContent('1 item is no longer in the library.');
		expect(within(card).getByRole('button', { name: 'Stage' })).toBeEnabled();
	});

	it('stages the draft and hands back the proposal', async () => {
		const seen = stubApi({
			'POST /api/v1/chat-drafts/d1/stage': { status: 201, body: { id: 'p9' } }
		});
		const onstaged = vi.fn();
		render(DraftCard, { draft: draft(), onstaged });
		await fireEvent.click(screen.getByRole('button', { name: 'Stage' }));
		await vi.waitFor(() => expect(onstaged).toHaveBeenCalledWith('p9'));
		expect(seen).toHaveLength(1);
	});

	it('shows a staged draft with a link to its proposal instead of Stage', () => {
		render(DraftCard, { draft: draft({ proposalId: 'p9' }), onstaged: () => {} });
		expect(screen.queryByRole('button', { name: 'Stage' })).not.toBeInTheDocument();
		expect(screen.getByText('Staged')).toBeInTheDocument();
		expect(screen.getByRole('link', { name: 'Open in the review queue' })).toHaveAttribute(
			'href',
			'/proposals/p9'
		);
	});

	it('says in words why a collection cannot be staged by someone who is not the owner', async () => {
		stubApi({
			'POST /api/v1/chat-drafts/d1/stage': { status: 404, body: { detail: 'no such draft' } }
		});
		const onstaged = vi.fn();
		render(DraftCard, { draft: draft(), onstaged });
		await fireEvent.click(screen.getByRole('button', { name: 'Stage' }));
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
		await fireEvent.click(screen.getByRole('button', { name: 'Stage' }));
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'an item of this draft is no longer in the library'
		);
		expect(screen.getByRole('button', { name: 'Stage' })).toBeEnabled();
	});
});
