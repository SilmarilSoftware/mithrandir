import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { FakeEventSource } from '#lib/testing/eventsource.ts';
import { stubApi } from '#lib/testing/fetch.ts';
import Categorize from './Categorize.svelte';

const path = '/api/v1/libraries/l1/categorize';
const job = (status: string, progressDone = 0, progressTotal = 0, error?: string) => ({
	id: 'j1',
	type: 'proposals.categorize',
	status,
	attempts: 1,
	progressDone,
	progressTotal,
	error
});
const state = (body: Record<string, unknown> = {}) => ({
	status: 200,
	body: { available: true, judged: 0, kept: 0, judgedBefore: 0, remaining: 0, ...body }
});

beforeEach(() => vi.stubGlobal('EventSource', FakeEventSource));
afterEach(() => vi.unstubAllGlobals());

describe('Categorize', () => {
	it('runs a categorization and follows its progress to the review queue', async () => {
		const seen = stubApi({
			[`GET ${path}`]: [
				state(),
				state({ job: job('queued') }),
				state({ job: job('running', 3, 7), judged: 3, kept: 2 }),
				state()
			],
			[`POST ${path}`]: { status: 202, body: { job: job('queued'), started: true } }
		});
		render(Categorize, { libraryId: 'l1' });
		const button = await screen.findByRole('button', { name: 'Run categorization' });
		await vi.waitFor(() => expect(button).toBeEnabled());

		await fireEvent.click(button);
		expect(await screen.findByText('Waiting to start.')).toBeInTheDocument();
		expect(button).toBeDisabled();
		expect(seen.filter((r) => r.method === 'POST')).toHaveLength(1);

		const stream = FakeEventSource.last!;
		stream.send('job', job('running', 3, 7));
		expect(await screen.findByText('3 of 7 groups judged · 2 kept')).toBeInTheDocument();
		expect(screen.getByRole('progressbar', { name: 'Categorization progress' })).toHaveAttribute(
			'aria-valuenow',
			'3'
		);

		stream.send('job', job('succeeded', 7, 7));
		const link = await screen.findByRole('link', { name: 'Open the review queue' });
		expect(link).toHaveAttribute('href', '/review?library=l1');
		expect(button).toBeEnabled();
	});

	it('says why it cannot run', async () => {
		stubApi({
			[`GET ${path}`]: state({
				available: false,
				unavailable: 'only the server owner can auto-categorize its libraries'
			})
		});
		render(Categorize, { libraryId: 'l1' });
		expect(
			await screen.findByText('only the server owner can auto-categorize its libraries')
		).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Run categorization' })).toBeDisabled();
	});

	it('reports a failed run, and that running again continues it', async () => {
		stubApi({
			[`GET ${path}`]: [state({ job: job('running', 3, 7), judged: 3 }), state({ judged: 3 })]
		});
		render(Categorize, { libraryId: 'l1' });
		expect(await screen.findByText(/3 of 7 groups judged/)).toBeInTheDocument();
		FakeEventSource.last!.send('job', job('failed', 3, 7, 'judge group x: connection refused'));
		expect(await screen.findByRole('alert')).toHaveTextContent(
			'Categorization stopped: judge group x: connection refused. Run it again to continue where it stopped.'
		);
	});

	it('mentions a run that stopped before this page opened', async () => {
		stubApi({ [`GET ${path}`]: state({ judged: 4, kept: 1 }) });
		render(Categorize, { libraryId: 'l1' });
		expect(
			await screen.findByText('A run stopped after 4 groups. Running again continues from there.')
		).toBeInTheDocument();
	});

	it('offers the next batch while groups are left, and says when none are', async () => {
		stubApi({
			[`GET ${path}`]: [
				state({ judgedBefore: 25, remaining: 111 }),
				state({ judgedBefore: 136, remaining: 0 })
			]
		});
		render(Categorize, { libraryId: 'l1' });
		expect(
			await screen.findByText(
				'111 more groups have not been judged yet. Run again for the next batch.'
			)
		).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Find more' })).toBeEnabled();

		FakeEventSource.last!.send('job', { ...job('succeeded', 25, 25), id: 'other' });
		expect(
			await screen.findByText(
				'Every group found in this library has been judged. New titles are picked up after a sync.'
			)
		).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Run categorization' })).toBeEnabled();
	});

	it('shows why a run could not start', async () => {
		stubApi({
			[`GET ${path}`]: state(),
			[`POST ${path}`]: {
				status: 409,
				body: { detail: 'no model is picked for categorization; pick one in the model settings' }
			}
		});
		render(Categorize, { libraryId: 'l1' });
		const button = await screen.findByRole('button', { name: 'Run categorization' });
		await vi.waitFor(() => expect(button).toBeEnabled());
		await fireEvent.click(button);
		expect(await screen.findByRole('alert')).toHaveTextContent('pick one in the model settings');
	});

	it('shows the estimate before a run and the tokens the last run used', async () => {
		stubApi({
			[`GET ${path}`]: state({
				remaining: 6,
				judgedBefore: 25,
				estimate: {
					groups: 6,
					tokensLow: 5200,
					tokensHigh: 11300,
					costLow: 0.0164,
					costHigh: 0.0346
				},
				lastRun: {
					jobId: 'j0',
					status: 'succeeded',
					finishedAt: '2026-11-26T06:00:00Z',
					calls: 25,
					inputTokens: 21040,
					outputTokens: 1830,
					cacheReadTokens: 16000,
					cacheWriteTokens: 800
				}
			})
		});
		render(Categorize, { libraryId: 'l1' });
		expect(
			await screen.findByText('Next run: 6 groups, about 5,200 to 11,300 tokens, $0.02 to $0.03.')
		).toBeInTheDocument();
		expect(
			screen.getByText(
				'Last run: 25 model calls, 21,040 tokens in and 1,830 out. 16,000 of the tokens in were read from the prompt cache.'
			)
		).toBeInTheDocument();
	});

	it('shows no cost for a model without a price', async () => {
		stubApi({
			[`GET ${path}`]: state({
				remaining: 1,
				estimate: { groups: 1, tokensLow: 900, tokensHigh: 1950 }
			})
		});
		render(Categorize, { libraryId: 'l1' });
		expect(
			await screen.findByText('Next run: 1 group, about 900 to 1,950 tokens.')
		).toBeInTheDocument();
	});
});
