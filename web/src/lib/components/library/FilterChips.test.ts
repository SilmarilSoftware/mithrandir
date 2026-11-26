import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import FilterChips from './FilterChips.svelte';

describe('FilterChips', () => {
	it('links each chip and marks the current one', () => {
		render(FilterChips, {
			chips: [
				{ label: 'All films', href: '/libraries/l1', current: false },
				{ label: '1920s', href: '/libraries/l1?decade=1920', current: true }
			]
		});
		const nav = screen.getByRole('navigation', { name: 'Filters' });
		expect(within(nav).getByRole('link', { name: 'All films' })).not.toHaveAttribute(
			'aria-current'
		);
		expect(within(nav).getByRole('link', { name: '1920s' })).toHaveAttribute(
			'aria-current',
			'true'
		);
		expect(within(nav).getByRole('link', { name: '1920s' })).toHaveAttribute(
			'href',
			'/libraries/l1?decade=1920'
		);
	});
});
