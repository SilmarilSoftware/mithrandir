import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { mainPlaces } from '#lib/shell/routes.ts';
import { html } from '#lib/testing/snippet.ts';
import AccountMenu from './AccountMenu.svelte';
import AppShell from './AppShell.svelte';
import AuthLayout from './AuthLayout.svelte';
import BackLink from './BackLink.svelte';
import EmptyState from './EmptyState.svelte';
import ErrorState from './ErrorState.svelte';
import LoadingState from './LoadingState.svelte';
import PageHeader from './PageHeader.svelte';

const nav = [
	{ href: '/', label: 'Home' },
	{ href: '/collections', label: 'Collections', also: ['/libraries'] },
	{ href: '/review', label: 'Review', badge: 3 }
];

describe('AppShell', () => {
	it('shows the places in the top bar and as phone tabs, with the actions and page', () => {
		render(AppShell, {
			nav,
			current: '/review',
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
		const home = screen.getByRole('link', { name: 'Mithrandir' });
		expect(home).toHaveAttribute('href', '/');
		// The wizard sits by the name, hidden from screen readers.
		expect(within(home).getByTestId('brand-wizard')).toHaveAttribute('aria-hidden', 'true');
		// No library picker: each page that needs a library offers its own.
		expect(within(screen.getByRole('banner')).queryByRole('combobox')).not.toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Account' })).toBeInTheDocument();
		expect(screen.getByRole('main')).toHaveTextContent('page body');
		expect(screen.queryByRole('contentinfo')).not.toBeInTheDocument();
	});

	it.each(['/collections/o1', '/libraries/l2/items/i9'])(
		'marks the place for the current page %s, including its sub-pages and the pages it leads to',
		(current) => {
			render(AppShell, { nav, current, children: html('<p></p>') });
			const main = within(screen.getByRole('navigation', { name: 'Main' }));
			expect(main.getByRole('link', { name: 'Collections' })).toHaveAttribute(
				'aria-current',
				'page'
			);
			expect(main.getByRole('link', { name: 'Home' })).not.toHaveAttribute('aria-current');
		}
	);

	it('lists the places, with Activity and Settings left off the phone tabs', () => {
		render(AppShell, { nav: mainPlaces(2), current: '/', children: html('<p></p>') });
		const labels = (name: string) =>
			within(screen.getByRole('navigation', { name }))
				.getAllByRole('link')
				.map((a) => a.textContent?.replace(/\d+$/, '').trim());
		expect(labels('Main')).toEqual([
			'Home',
			'Chat',
			'Review',
			'Collections',
			'Activity',
			'Settings'
		]);
		expect(labels('Tabs')).toEqual(['Home', 'Chat', 'Review', 'Collections']);
		// The top bar has no separate gear button: Settings is one of the tabs.
		expect(
			within(screen.getByRole('banner')).getAllByRole('link', { name: 'Settings' })
		).toHaveLength(1);
	});

	it.each(['/settings', '/settings/libraries'])('marks Settings as current on %s', (current) => {
		render(AppShell, { nav: mainPlaces(0), current, children: html('<p></p>') });
		const main = within(screen.getByRole('navigation', { name: 'Main' }));
		expect(main.getByRole('link', { name: 'Settings' })).toHaveAttribute('aria-current', 'page');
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

	it('shows a loading bar in the top bar while the next page loads', async () => {
		const shell = render(AppShell, { nav, current: '/', children: html('<p></p>') });
		expect(screen.queryByRole('progressbar')).toBeNull();

		await shell.rerender({ nav, current: '/', loading: true, children: html('<p></p>') });
		expect(
			within(screen.getByRole('banner')).getByRole('progressbar', { name: 'Loading the page' })
		).toBeInTheDocument();

		await shell.rerender({ nav, current: '/', loading: false, children: html('<p></p>') });
		expect(screen.queryByRole('progressbar')).toBeNull();
	});
});

describe('AccountMenu', () => {
	it('opens to Activity, Settings and Sign out, and closes on Escape', async () => {
		const onsignout = vi.fn();
		render(AccountMenu, { name: 'Mike', onsignout });
		const button = screen.getByRole('button', { name: 'Account' });
		expect(screen.getByTestId('signed-in-user')).toHaveTextContent('Mike');
		expect(button).toHaveAttribute('aria-expanded', 'false');
		await fireEvent.click(button);
		expect(screen.getByRole('link', { name: 'Activity' })).toHaveAttribute('href', '/activity');
		expect(screen.getByRole('link', { name: 'Settings' })).toHaveAttribute('href', '/settings');
		screen.getByRole('link', { name: 'Activity' }).focus();
		await fireEvent.keyDown(window, { key: 'Escape' });
		expect(button).toHaveFocus();
		expect(button).toHaveAttribute('aria-expanded', 'false');
		await fireEvent.click(button);
		await fireEvent.click(screen.getByRole('button', { name: 'Sign out' }));
		expect(onsignout).toHaveBeenCalledOnce();
		expect(screen.queryByRole('button', { name: 'Sign out' })).not.toBeInTheDocument();
	});

	it('closes without taking focus back when tabbing out of the menu', async () => {
		render(AccountMenu, { name: 'Mike', onsignout: vi.fn() });
		const trigger = screen.getByRole('button', { name: 'Account' });
		await fireEvent.click(trigger);
		const last = screen.getByRole('button', { name: 'Sign out' });
		await fireEvent.focusOut(last, { relatedTarget: document.body });
		expect(trigger).toHaveAttribute('aria-expanded', 'false');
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
	it('shows the wizard, the name, the page and the footer', () => {
		render(AuthLayout, {
			children: html('<p>sign-in card</p>'),
			footer: html('<p>Server 1.0</p>')
		});
		expect(screen.getByRole('heading', { level: 1, name: 'Mithrandir' })).toBeInTheDocument();
		expect(screen.getByTestId('brand-wizard')).toHaveAttribute('aria-hidden', 'true');
		expect(screen.getByRole('main')).toHaveTextContent('sign-in card');
		expect(screen.getByRole('contentinfo')).toHaveTextContent('Server 1.0');
	});
});
