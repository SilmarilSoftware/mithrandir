import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import ProposalCard from './ProposalCard.svelte';

const proposal = (n: number) => ({
	id: 'p1',
	libraryId: 'l1',
	runId: 'r1',
	title: 'Makoto Shinkai',
	type: 'director',
	target: 'collection',
	state: 'staged',
	editable: true,
	explanation: 'Every Shinkai feature.',
	itemCount: n,
	items: Array.from({ length: n }, (_, i) => ({ id: `i${i}`, title: `Film ${i}`, year: 2000 + i })),
	createdAt: '2026-11-28T00:00:00Z',
	updatedAt: '2026-11-28T00:00:00Z'
});

describe('ProposalCard', () => {
	it.each([
		[1, 'Collection · director · 1 movie'],
		[3, 'Collection · director · 3 movies'],
		[6, 'Collection · director · 6 movies']
	])(
		'says how many movies a proposal with %i has, and no count beside the posters',
		(n, eyebrow) => {
			// @ts-expect-error the fixture leaves out fields the card does not read
			render(ProposalCard, { proposal: proposal(n), onapprove: () => {} });
			expect(screen.getByText(eyebrow)).toBeInTheDocument();
			const stack = screen.getByRole('img');
			expect(stack).not.toHaveTextContent('+');
			expect(stack.children).toHaveLength(3);
		}
	);
});
