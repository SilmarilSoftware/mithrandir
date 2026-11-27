import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { html } from '$lib/testing/snippet';
import AccountMenu from './AccountMenu.svelte';
import AppShell from './AppShell.svelte';
import AuthLayout from './AuthLayout.svelte';
import BackLink from './BackLink.svelte';
import EmptyState from './EmptyState.svelte';
import ErrorState from './ErrorState.svelte';
import LibrarySwitcher from './LibrarySwitcher.svelte';
import LoadingState from './LoadingState.svelte';
import PageHeader from './PageHeader.svelte';

const nav = [
	{ href: '/', label: 'Home' },
	{ href: '/libraries/l1', label: 'Library', match: '/libraries' },
	{ href: '/review', label: 'Review', badge: 3 }
];

describe('AppShell', () => {
	it('shows the places in the top bar and as phone tabs, with the switcher, actions and page', () => {
		render(AppShell, {
			nav,
			current: '/review',
			switcher: html('<select aria-label="Library"></select>'),
			actions: html('<button>Account</button>'),
			children: html('<p>page body</p>')
		});
		for (const name of ['Main', 'Tabs']) {
			const bar = within(screen.getByRole('navigation', { name }));
			expect(bar.getByRole('link', { name: 'Home' })).toHaveAttribute('href', '/');
			expect(bar.getByRole('link', { name: 'Review, 3 waiting' })).toHaveAttribute(
				'aria-current',
				'page'
			);
		}
		expect(screen.getByRole('link', { name: 'Mithrandir' })).toHaveAttribute('href', '/');
		expect(screen.getByRole('combobox', { name: 'Library' })).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Account' })).toBeInTheDocument();
		expect(screen.getByRole('main')).toHaveTextContent('page body');
		expect(screen.queryByRole('contentinfo')).not.toBeInTheDocument();
	});

	it('marks the place for the current page, including its sub-pages', () => {
		render(AppShell, { nav, current: '/libraries/l2/items/i9', children: html('<p></p>') });
		const main = within(screen.getByRole('navigation', { name: 'Main' }));
		expect(main.getByRole('link', { name: 'Library' })).toHaveAttribute('aria-current', 'page');
		expect(main.getByRole('link', { name: 'Home' })).not.toHaveAttribute('aria-current');
	});

	it('hides a badge with nothing in it', () => {
		render(AppShell, {
			nav: [{ href: '/review', label: 'Review', badge: 0 }],
			current: '/',
			children: html('<p></p>')
		});
		const main = within(screen.getByRole('navigation', { name: 'Main' }));
		expect(main.getByRole('link', { name: 'Review' })).toHaveTextContent(/^Review$/);
	});
});

describe('LibrarySwitcher', () => {
	const lib = (id: string, title: string, serverName = 'Basement') => ({
		id,
		title,
		serverName,
		connectionId: 'c1',
		mediaType: 'movie',
		enabled: true,
		itemCount: 1,
		syncedAt: null,
		syncState: 'synced' as const
	});

	it('shows the selected library and reports a new pick', async () => {
		const onpick = vi.fn();
		render(LibrarySwitcher, {
			libraries: [lib('l1', 'Movies'), lib('l2', 'Anime')],
			value: 'l2',
			onpick
		});
		const select = screen.getByRole('combobox', { name: 'Library' });
		expect(select).toHaveValue('l2');
		await fireEvent.change(select, { target: { value: 'l1' } });
		expect(onpick).toHaveBeenCalledWith('l1');
	});

	it('names the server only when two libraries share a name', () => {
		render(LibrarySwitcher, {
			libraries: [lib('l1', 'Movies'), lib('l2', 'Movies', 'Attic'), lib('l3', 'Anime')],
			value: 'l1',
			onpick: () => {}
		});
		expect(screen.getByRole('option', { name: 'Movies · Attic' })).toBeInTheDocument();
		expect(screen.getByRole('option', { name: 'Anime' })).toBeInTheDocument();
	});

	it('is absent without libraries', () => {
		render(LibrarySwitcher, { libraries: [], value: '', onpick: () => {} });
		expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
	});
});

describe('AccountMenu', () => {
	it('opens to Settings and Sign out, and closes on Escape', async () => {
		const onsignout = vi.fn();
		render(AccountMenu, { name: 'Mike', onsignout });
		const button = screen.getByRole('button', { name: 'Account' });
		expect(screen.getByTestId('signed-in-user')).toHaveTextContent('Mike');
		expect(button).toHaveAttribute('aria-expanded', 'false');
		await fireEvent.click(button);
		expect(screen.getByRole('link', { name: 'Settings' })).toHaveAttribute('href', '/settings');
		await fireEvent.keyDown(window, { key: 'Escape' });
		expect(button).toHaveAttribute('aria-expanded', 'false');
		await fireEvent.click(button);
		await fireEvent.click(screen.getByRole('button', { name: 'Sign out' }));
		expect(onsignout).toHaveBeenCalledOnce();
		expect(screen.queryByRole('button', { name: 'Sign out' })).not.toBeInTheDocument();
	});

	it('switches the theme without closing', async () => {
		render(AccountMenu, { name: 'Mike', onsignout: vi.fn() });
		await fireEvent.click(screen.getByRole('button', { name: 'Account' }));
		const group = within(screen.getByRole('group', { name: 'Theme' }));
		expect(group.getByRole('button', { name: 'System' })).toHaveAttribute('aria-pressed', 'true');
		await fireEvent.click(group.getByRole('button', { name: 'Light' }));
		expect(group.getByRole('button', { name: 'Light' })).toHaveAttribute('aria-pressed', 'true');
		expect(group.getByRole('button', { name: 'System' })).toHaveAttribute('aria-pressed', 'false');
		expect(document.documentElement.dataset.theme).toBe('light');
		expect(screen.getByRole('button', { name: 'Account' })).toHaveAttribute(
			'aria-expanded',
			'true'
		);
		await fireEvent.click(group.getByRole('button', { name: 'System' }));
		localStorage.clear();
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
