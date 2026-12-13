import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import TurnDebug from './TurnDebug.svelte';

const debug = {
	system: 'You help the user build collections.',
	tools: ['filter_library', 'draft_proposal'],
	messages: [{ role: 'user' as const, text: 'Comedies?', toolCalls: [], toolResults: [] }],
	rounds: [
		{
			reply: {
				role: 'assistant' as const,
				text: '',
				toolCalls: [{ id: 'call-1', name: 'filter_library', input: { genre: 'Comedy' } }],
				toolResults: []
			},
			results: [{ callId: 'call-1', name: 'filter_library', output: { total: 2 } }],
			inputTokens: 300,
			outputTokens: 12,
			cacheReadTokens: 0,
			cacheWriteTokens: 0
		},
		{
			reply: { role: 'assistant' as const, text: 'Two comedies.', toolCalls: [], toolResults: [] },
			results: [],
			inputTokens: 420,
			outputTokens: 6,
			cacheReadTokens: 0,
			cacheWriteTokens: 0
		}
	]
};

describe('TurnDebug', () => {
	it('shows the prompt, tools, conversation and each call with its tokens', () => {
		render(TurnDebug, { debug });

		expect(screen.getByTestId('turn-totals')).toHaveTextContent(
			'2 model calls, 720 input and 18 output tokens'
		);
		expect(screen.getByText('You help the user build collections.')).toBeInTheDocument();
		const tools = within(screen.getByRole('list', { name: 'Tools' }));
		expect(tools.getAllByRole('listitem').map((li) => li.textContent?.trim())).toEqual([
			'filter_library',
			'draft_proposal'
		]);
		expect(screen.getByText('Comedies?')).toBeInTheDocument();
		expect(screen.getByText(/call filter_library/)).toHaveTextContent('"genre": "Comedy"');
		expect(screen.getByText(/result filter_library/)).toHaveTextContent('"total": 2');
		expect(screen.getByText('Two comedies.')).toBeInTheDocument();
		expect(screen.getByText('420 input, 6 output tokens')).toBeInTheDocument();
		expect(screen.queryByRole('alert')).not.toBeInTheDocument();
	});

	it('shows why a turn failed and the request of a call without tools', () => {
		render(TurnDebug, {
			debug: {
				...debug,
				error: 'the model could not draft a valid proposal',
				rounds: [
					{
						...debug.rounds[1],
						request: [
							{
								role: 'user' as const,
								text: 'Answer with corrected arguments.',
								toolCalls: [],
								toolResults: []
							}
						]
					}
				]
			}
		});

		expect(screen.getByRole('alert')).toHaveTextContent('could not draft a valid proposal');
		expect(screen.getByText('Answer with corrected arguments.')).toBeInTheDocument();
		expect(screen.getByTestId('turn-totals')).toHaveTextContent('1 model call,');
	});

	it('shows the input tokens read from and written to the prompt cache', () => {
		render(TurnDebug, {
			debug: {
				...debug,
				rounds: [
					{ ...debug.rounds[0], cacheWriteTokens: 280 },
					{ ...debug.rounds[1], cacheReadTokens: 280, cacheWriteTokens: 30 }
				]
			}
		});

		expect(screen.getByTestId('turn-totals')).toHaveTextContent(
			'720 input and 18 output tokens, of the input 280 read from the prompt cache and 310 written to it'
		);
		expect(
			screen.getByText(
				'420 input, 6 output tokens, of the input 280 read from the prompt cache and 30 written to it'
			)
		).toBeInTheDocument();
	});

	it('folds the prompt, tools and conversation of an earlier turn', () => {
		render(TurnDebug, { debug, full: false });

		const fold = screen.getByText('Prompt, tools and conversation sent').closest('details')!;
		expect(fold).not.toHaveAttribute('open');
		expect(within(fold).getByText('You help the user build collections.')).toBeInTheDocument();
		expect(screen.getByText('Two comedies.').closest('details')).toBeNull();
	});
});
