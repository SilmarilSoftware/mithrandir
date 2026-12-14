import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import type { components } from '#lib/api/schema.js';
import UsageReport from './UsageReport.svelte';

type Report = components['schemas']['UsageOutputBody'];

const cells = (row: HTMLElement) =>
	[...row.querySelectorAll('th, td')].map((c) => c.textContent?.replace(/\s+/g, ' ').trim());
const days = ['2026-11-21T08:00:00Z', '2026-11-22T08:00:00Z', '2026-11-23T08:00:00Z'];
const report = (over: Partial<Report> = {}): Report => ({
	since: days[0],
	until: '2026-11-24T08:00:00Z',
	bucketDays: 1,
	buckets: days,
	totals: {
		users: 3,
		owners: 1,
		sharedUsers: 2,
		servers: 1,
		libraries: 2,
		films: 212_000,
		searchable: 200_000,
		collections: 14,
		playlists: 3,
		autoApply: 2,
		chats: 41
	},
	users: [
		{
			id: 'u1',
			name: 'Mike',
			role: 'admin',
			disabled: false,
			ownedServers: 1,
			sharedServers: 0,
			libraries: 2,
			films: 212_000,
			chats: 30,
			collections: 14,
			playlists: 0,
			autoApply: 2
		},
		{
			id: 'u2',
			name: 'Sam',
			role: 'member',
			disabled: true,
			ownedServers: 0,
			sharedServers: 1,
			libraries: 1,
			films: 1200,
			chats: 11,
			collections: 0,
			playlists: 3,
			autoApply: 0
		}
	],
	chats: { new: [1, 0, 2], fromCollection: [0, 1, 0], fromFilm: [0, 0, 0], messages: [4, 1, 9] },
	models: [
		{
			provider: 'Anthropic',
			model: 'claude-sonnet-5-5',
			tokens: [1000, 0, 4000],
			calls: 12,
			failedCalls: 1,
			inputTokens: 4500,
			outputTokens: 500,
			cacheReadTokens: 3000
		}
	],
	vectors: { stored: 200_000, bytes: 307_200_000, dimensions: 384, earlier: 0, earlierBytes: 0 },
	...over
});

describe('UsageReport', () => {
	it('leads with what the instance has and what happened in the period', () => {
		render(UsageReport, { report: report() });
		const stat = (label: string) => screen.getByText(label, { selector: 'dt' }).parentElement;
		expect(stat('People')).toHaveTextContent('3 1 own a server · 2 shared');
		expect(stat('Plex servers')).toHaveTextContent('1 2 libraries');
		expect(stat('Films')).toHaveTextContent('212K 200K searchable');
		expect(stat('Collections')).toHaveTextContent('14 2 with auto-add on');
		expect(stat('Chats')).toHaveTextContent('41 14 messages in this period');
		expect(stat('Model tokens')).toHaveTextContent('5,000 in this period');
		expect(stat('Search vectors')).toHaveTextContent('200K 384 dimensions · 307.2 MB');
	});

	it('charts chats, messages and tokens, and lists models and people', () => {
		render(UsageReport, { report: report() });
		expect(
			screen.getByRole('img', { name: 'Chats started: 4 chats from Nov 21 to Nov 23' })
		).toBeVisible();
		expect(screen.getByRole('img', { name: /^Messages sent: 14 messages/ })).toBeVisible();
		expect(screen.getByRole('img', { name: /^Model tokens: 5,000 tokens/ })).toBeVisible();

		const models = screen.getByRole('table', { name: 'Model calls in this period' });
		expect(cells(within(models).getAllByRole('row')[1])).toEqual([
			'claude-sonnet-5-5 Anthropic',
			'12',
			'4,500',
			'500',
			'3,000',
			'1'
		]);

		const people = within(screen.getByRole('table', { name: 'People' })).getAllByRole('row');
		expect(cells(people[1])).toEqual([
			'Mike Admin',
			'1 owner',
			'2',
			'212K',
			'30',
			'14 2 auto-add',
			'0'
		]);
		expect(cells(people[2])).toEqual(['Sam Disabled', '1 shared', '1', '1,200', '11', '0', '3']);
	});

	it('names a model two providers serve with its provider', () => {
		const qwen = (provider: string, tokens: number[]) => ({
			provider,
			model: 'qwen3:1.7b',
			tokens,
			calls: 1,
			failedCalls: 0,
			inputTokens: tokens.reduce((a, b) => a + b, 0),
			outputTokens: 0,
			cacheReadTokens: 0
		});
		render(UsageReport, {
			report: report({ models: [qwen('Ollama', [5, 0, 0]), qwen('Ollama GPU', [0, 0, 7])] })
		});
		const legend = screen.getByRole('list', { name: 'Model tokens legend' });
		expect([...legend.querySelectorAll('li')].map((li) => li.textContent?.trim())).toEqual([
			'qwen3:1.7b (Ollama)',
			'qwen3:1.7b (Ollama GPU)'
		]);
	});

	it('says when nothing happened and no vectors are stored', () => {
		render(UsageReport, {
			report: report({
				chats: {
					new: [0, 0, 0],
					fromCollection: [0, 0, 0],
					fromFilm: [0, 0, 0],
					messages: [0, 0, 0]
				},
				models: [],
				vectors: { stored: 0, bytes: 0, dimensions: 0, earlier: 5, earlierBytes: 7680 }
			})
		});
		expect(screen.getAllByText('None in this period.')).toHaveLength(3);
		expect(screen.queryByRole('table', { name: 'Model calls in this period' })).toBeNull();
		expect(screen.getByText(/5 vectors, 8 KB, from models no index uses now/)).toBeVisible();
	});
});
