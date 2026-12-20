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
			cacheReadTokens: 3000,
			timedOut: 1
		}
	],
	vectors: { stored: 200_000, bytes: 307_200_000, dimensions: 384, earlier: 0, earlierBytes: 0 },
	activity: { owners: [1, 0, 1], shared: [0, 2, 1], people: 3, lastWeek: 2 },
	proposals: [
		{ provider: 'Anthropic', model: 'claude-haiku-5-5', drafted: 12, approved: 6, rejected: 2 },
		{ provider: '', model: '', drafted: 3, approved: 0, rejected: 0 }
	],
	replies: { count: 14, failed: 1, toolCalls: 21, medianMs: 2400, p90Ms: 65_000 },
	plex: {
		webhooks: [0, 3, 1],
		added: [2, 0, 5],
		removed: [0, 1, 0],
		syncs: [
			{
				id: 'pms-jvision',
				name: 'JVision',
				syncs: 9,
				failed: 1,
				medianMs: 4200,
				longestMs: 95_000,
				lastAt: '2026-11-23T20:00:00Z'
			}
		],
		changedCollections: 2,
		changedPlaylists: 1
	},
	housekeeping: {
		uncategorized: 12,
		database: { fileBytes: 812_000_000, freeBytes: 40_000_000 },
		compactedAt: null
	},
	...over
});

describe('UsageReport', () => {
	it('leads with what the instance has and what happened in the period', () => {
		render(UsageReport, { report: report() });
		const stat = (label: string) => screen.getByText(label, { selector: 'dt' }).parentElement;
		expect(stat('People')).toHaveTextContent('3 1 own a server · 2 shared');
		expect(stat('Plex servers')).toHaveTextContent('1 2 libraries');
		expect(stat('Titles')).toHaveTextContent('212K 200K searchable');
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
		expect(
			screen.getByRole('img', { name: 'Active people: 5 people from Nov 21 to Nov 23' })
		).toBeVisible();
		expect(screen.getByText('3 people in this period, 2 in the last 7 days.')).toBeVisible();

		const models = screen.getByRole('table', { name: 'Model calls in this period' });
		expect(cells(within(models).getAllByRole('row')[1])).toEqual([
			'claude-sonnet-5-5 Anthropic',
			'12',
			'4,500',
			'500',
			'3,000 67%',
			'1 1 timed out'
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
			cacheReadTokens: 0,
			timedOut: 0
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

	it('shows how chat replied and what each model proposed', () => {
		render(UsageReport, { report: report() });
		const stat = (label: string) => screen.getByText(label, { selector: 'dt' }).parentElement;
		expect(stat('Half took under')).toHaveTextContent('2.4 s');
		expect(stat('Nine in ten under')).toHaveTextContent('1 min 5 s');
		expect(stat('Tools per reply')).toHaveTextContent('1.5');
		expect(stat('Failed')).toHaveTextContent('1 of 14');

		const rows = within(
			screen.getByRole('table', { name: 'Proposals by model in this period' })
		).getAllByRole('row');
		expect(cells(rows[1])).toEqual(['claude-haiku-5-5 Anthropic', '12', '6', '2', '75%']);
		expect(cells(rows[2])).toEqual(['No model', '3', '0', '0', '–']);
	});

	it('keeps apart two servers Plex gives the same name', () => {
		const plex = report().plex;
		const jvision = plex.syncs![0];
		render(UsageReport, {
			report: report({
				plex: { ...plex, syncs: [jvision, { ...jvision, id: 'pms-other', syncs: 2, failed: 0 }] }
			})
		});
		const rows = within(
			screen.getByRole('table', { name: 'Plex syncs in this period' })
		).getAllByRole('row');
		expect(rows.map((row) => cells(row).slice(0, 3))).toEqual([
			['Server', 'Syncs', 'Failed'],
			['JVision', '9', '1'],
			['JVision', '2', '0']
		]);
	});

	it("shows each server's syncs, what Plex sent and what Mithrandir wrote to it", () => {
		render(UsageReport, { report: report() });
		const rows = within(
			screen.getByRole('table', { name: 'Plex syncs in this period' })
		).getAllByRole('row');
		expect(cells(rows[1])).toEqual([
			'JVision',
			'9',
			'1',
			'4.2 s',
			'1 min 35 s',
			expect.stringMatching(/^Nov 2[34], \d{1,2}:\d{2} [AP]M$/)
		]);
		expect(screen.getByRole('img', { name: /^Webhook events: 4 events/ })).toBeVisible();
		expect(screen.getByRole('img', { name: /^Titles written to Plex: 8 titles/ })).toBeVisible();

		const note = screen.getByText(/changed in Plex/).closest('p');
		expect(note).toHaveTextContent(
			'2 collections and 1 playlist changed in Plex since Mithrandir last wrote them.'
		);
		expect(within(note!).getByRole('link', { name: 'Open Collections' })).toHaveAttribute(
			'href',
			'/collections'
		);
	});

	it('lists the work waiting and the database', () => {
		render(UsageReport, { report: report() });
		const fact = (label: string) => screen.getByText(label, { selector: 'dt' }).nextElementSibling;
		expect(fact('Waiting for auto-categorize')).toHaveTextContent('12 groups of titles');
		expect(fact('Not yet searchable')).toHaveTextContent('12K titles');
		expect(fact('Database')).toHaveTextContent('812.0 MB, 40.0 MB of it free');
		expect(fact('Last compacted')).toHaveTextContent('Not in this period · Monitoring');
		expect(screen.getByRole('link', { name: 'Monitoring' })).toHaveAttribute(
			'href',
			'/settings/monitoring'
		);
	});

	it('leaves out reply times when no reply worked', () => {
		render(UsageReport, {
			report: report({ replies: { count: 2, failed: 2, toolCalls: 0, medianMs: 0, p90Ms: 0 } })
		});
		expect(screen.queryByText('Half took under', { selector: 'dt' })).toBeNull();
		expect(screen.getByText('Failed', { selector: 'dt' }).parentElement).toHaveTextContent(
			'2 of 2'
		);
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
				vectors: { stored: 0, bytes: 0, dimensions: 0, earlier: 5, earlierBytes: 7680 },
				activity: { owners: [0, 0, 0], shared: [0, 0, 0], people: 0, lastWeek: 0 },
				proposals: [],
				replies: { count: 0, failed: 0, toolCalls: 0, medianMs: 0, p90Ms: 0 },
				plex: {
					webhooks: [0, 0, 0],
					added: [0, 0, 0],
					removed: [0, 0, 0],
					syncs: [],
					changedCollections: 0,
					changedPlaylists: 0
				}
			})
		});
		expect(screen.getAllByText('None in this period.')).toHaveLength(6);
		expect(screen.getByText('No syncs in this period.')).toBeVisible();
		expect(screen.queryByText(/changed in Plex/)).toBeNull();
		expect(screen.getByText('No chat replies in this period.')).toBeVisible();
		expect(screen.getByText('No proposals in this period.')).toBeVisible();
		expect(screen.queryByRole('table', { name: 'Model calls in this period' })).toBeNull();
		expect(screen.getByText(/5 vectors, 8 KB, from models no index uses now/)).toBeVisible();
	});
});
