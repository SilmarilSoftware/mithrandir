import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import Page from './+page.svelte';

describe('Settings > Usage', () => {
	it('marks the period shown and links the others', () => {
		render(Page, {
			data: {
				days: 90,
				report: null,
				settings: null,
				failure: 'Could not load the usage report.'
			} as never
		});
		const period = screen.getByRole('navigation', { name: 'Period' });
		expect(period.querySelector('[aria-current="page"]')).toHaveTextContent('90 days');
		expect(screen.getByRole('link', { name: '1 year' })).toHaveAttribute(
			'href',
			'/settings/usage?days=365'
		);
		expect(screen.getByRole('alert')).toHaveTextContent('Could not load the usage report.');
		expect(screen.queryByRole('combobox', { name: 'Keep usage for' })).toBeNull();
	});

	it('shows how long usage is kept', () => {
		render(Page, {
			data: { days: 30, report: null, settings: { retentionDays: 365 }, failure: 'x' } as never
		});
		const select = screen.getByRole('combobox', { name: 'Keep usage for' }) as HTMLSelectElement;
		expect(select.value).toBe('365');
	});
});
