import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import BarChart from './BarChart.svelte';

const buckets = ['2026-11-21T08:00:00Z', '2026-11-22T08:00:00Z', '2026-11-23T08:00:00Z'];
const cells = (row: HTMLElement) =>
	[...row.querySelectorAll('th, td')].map((c) => c.textContent?.replace(/\s+/g, ' ').trim());
const chart = (series: { name: string; values: number[] }[], bucketDays = 1) =>
	render(BarChart, { label: 'Chats started', unit: 'chats', buckets, bucketDays, series });

describe('BarChart', () => {
	it('stacks the series with a legend, a summary and a table of every bucket', async () => {
		const { container } = chart([
			{ name: 'New chat', values: [2, 0, 5] },
			{ name: 'From a film', values: [1, 0, 0] }
		]);
		expect(
			screen.getByRole('img', { name: 'Chats started: 8 chats from Nov 21 to Nov 23' })
		).toBeVisible();
		const legend = screen.getByRole('list', { name: 'Chats started legend' });
		expect(
			within(legend)
				.getAllByRole('listitem')
				.map((li) => li.textContent?.trim())
		).toEqual(['New chat', 'From a film']);
		// One segment per value above zero, in the series' colours.
		const fills = [...container.querySelectorAll('path')].map((p) => p.getAttribute('class'));
		expect(fills).toEqual(['fill-chart-1', 'fill-chart-2', 'fill-chart-1']);

		const table = screen.getByRole('table', { name: 'Chats started' });
		expect(within(table).getAllByRole('row').map(cells)).toEqual([
			['Day', 'New chat', 'From a film', 'Total'],
			['Nov 21', '2', '1', '3'],
			['Nov 22', '0', '0', '0'],
			['Nov 23', '5', '0', '5']
		]);
	});

	it("shows a column's values on hover", async () => {
		const { container } = chart(
			[
				{ name: 'New chat', values: [2, 0, 5] },
				{ name: 'From a film', values: [1, 0, 0] }
			],
			7
		);
		const targets = container.querySelectorAll('rect[data-bucket]');
		await fireEvent.pointerEnter(targets[0]);
		const tip = screen.getByRole('status');
		expect(tip).toHaveTextContent('Week of Nov 21');
		expect(tip).toHaveTextContent('New chat 2 From a film 1 Total 3 chats');
		await fireEvent.pointerLeave(container.querySelector('svg')!);
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('needs no legend for one series, and says when there is nothing', () => {
		const view = chart([{ name: 'Messages', values: [1, 2, 3] }]);
		expect(screen.queryByRole('list')).toBeNull();
		expect(screen.getByRole('img')).toBeVisible();
		view.unmount();
		chart([{ name: 'Messages', values: [0, 0, 0] }]);
		expect(screen.getByText('None in this period.')).toBeVisible();
		expect(screen.queryByRole('img')).toBeNull();
	});

	it('colours the folded rest grey', () => {
		const { container } = chart([
			{ name: 'a', values: [1, 1, 1] },
			{ name: 'Other', values: [1, 1, 1] }
		]);
		expect(container.querySelector('path:last-of-type')?.getAttribute('class')).toBe(
			'fill-chart-other'
		);
	});
});
