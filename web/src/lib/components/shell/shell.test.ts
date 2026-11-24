import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { html } from '$lib/testing/snippet';
import AppShell from './AppShell.svelte';
import AuthLayout from './AuthLayout.svelte';
import BackLink from './BackLink.svelte';
import EmptyState from './EmptyState.svelte';
import ErrorState from './ErrorState.svelte';
import LoadingState from './LoadingState.svelte';
import PageHeader from './PageHeader.svelte';

const nav = [
	{ href: '/libraries', label: 'Libraries' },
	{ href: '/servers', label: 'Servers' }
];

describe('AppShell', () => {
	it('shows the navigation, the account area and the page content', () => {
		render(AppShell, {
			nav,
			current: '/servers',
			account: html('<span>Mike</span>'),
			children: html('<p>page body</p>')
		});
		const main = screen.getByRole('navigation', { name: 'Main' });
		expect(main).toContainElement(screen.getByRole('link', { name: 'Libraries' }));
		expect(screen.getByText('Mike')).toBeInTheDocument();
		expect(screen.getByRole('main')).toHaveTextContent('page body');
	});

	it('marks the link for the current page, including its sub-pages', () => {
		render(AppShell, { nav, current: '/libraries/l1/items/i9', children: html('<p></p>') });
		expect(screen.getByRole('link', { name: 'Libraries' })).toHaveAttribute('aria-current', 'page');
		expect(screen.getByRole('link', { name: 'Servers' })).not.toHaveAttribute('aria-current');
	});

	it('opens and closes the menu on narrow screens', async () => {
		render(AppShell, { nav, current: '/', children: html('<p></p>') });
		const menu = screen.getByRole('button', { name: 'Menu' });
		expect(menu).toHaveAttribute('aria-expanded', 'false');
		await fireEvent.click(menu);
		expect(menu).toHaveAttribute('aria-expanded', 'true');
		await fireEvent.click(screen.getByRole('link', { name: 'Servers' }));
		expect(menu).toHaveAttribute('aria-expanded', 'false');
	});
});

describe('PageHeader', () => {
	it('shows the title, description and actions', () => {
		render(PageHeader, {
			title: 'Servers',
			description: 'Connect a Plex server.',
			actions: html('<button>Add</button>')
		});
		expect(screen.getByRole('heading', { name: 'Servers' })).toBeInTheDocument();
		expect(screen.getByText('Connect a Plex server.')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Add' })).toBeInTheDocument();
	});
});

describe('page states', () => {
	it('renders the empty state with its explanation', () => {
		render(EmptyState, { title: 'No servers yet', children: html('<span>Connect one.</span>') });
		expect(screen.getByText('No servers yet')).toBeInTheDocument();
		expect(screen.getByText('Connect one.')).toBeInTheDocument();
	});

	it('announces loading', () => {
		render(LoadingState, { label: 'Loading servers…' });
		expect(screen.getByRole('status')).toHaveTextContent('Loading servers…');
	});

	it('shows an error and retries on request', async () => {
		const onretry = vi.fn();
		render(ErrorState, { message: 'Plex did not answer.', onretry });
		expect(screen.getByRole('alert')).toHaveTextContent('Plex did not answer.');
		await fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
		expect(onretry).toHaveBeenCalledOnce();
	});

	it('has no retry button without a handler', () => {
		render(ErrorState, { message: 'Gone.' });
		expect(screen.queryByRole('button')).not.toBeInTheDocument();
	});
});

describe('BackLink', () => {
	it('links back to the parent page', () => {
		render(BackLink, { href: '/libraries', label: 'Libraries' });
		expect(screen.getByRole('link', { name: '← Libraries' })).toHaveAttribute('href', '/libraries');
	});
});

describe('AuthLayout', () => {
	it('shows the name, the page and the footer', () => {
		render(AuthLayout, {
			children: html('<p>sign-in card</p>'),
			footer: html('<p>Server 1.0</p>')
		});
		expect(screen.getByRole('heading', { level: 1, name: 'Mithrandir' })).toBeInTheDocument();
		expect(screen.getByRole('main')).toHaveTextContent('sign-in card');
		expect(screen.getByRole('contentinfo')).toHaveTextContent('Server 1.0');
	});
});
