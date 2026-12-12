import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { html } from '#lib/testing/snippet.ts';
import Badge from './Badge.svelte';
import Button from './Button.svelte';
import Card from './Card.svelte';
import Dialog from './Dialog.svelte';
import Field from './Field.svelte';
import Input from './Input.svelte';
import List from './List.svelte';
import ListItem from './ListItem.svelte';
import Progress from './Progress.svelte';
import Select from './Select.svelte';
import Sheet from './Sheet.svelte';
import Toaster from './Toaster.svelte';
import { toast, toasts } from './toast.svelte';

describe('Button', () => {
	it('is a plain button by default and runs its click handler', async () => {
		const onclick = vi.fn();
		render(Button, { onclick, children: html('<span>Save</span>') });
		const button = screen.getByRole('button', { name: 'Save' });
		expect(button).toHaveAttribute('type', 'button');
		expect(button).toHaveClass('bg-primary');
		await fireEvent.click(button);
		expect(onclick).toHaveBeenCalledOnce();
	});

	it('takes a variant, a size, extra classes and the disabled state', () => {
		render(Button, {
			variant: 'danger',
			size: 'sm',
			class: 'w-full',
			disabled: true,
			children: html('<span>Delete</span>')
		});
		const button = screen.getByRole('button', { name: 'Delete' });
		expect(button).toHaveClass('bg-danger', 'h-8', 'w-full');
		expect(button).not.toHaveClass('bg-primary');
		expect(button).toBeDisabled();
	});
});

describe('Input', () => {
	it('passes through attributes', () => {
		render(Input, { 'aria-label': 'Search titles', type: 'search', value: 'alien' });
		expect(screen.getByRole('searchbox', { name: 'Search titles' })).toHaveValue('alien');
	});
});

describe('Badge', () => {
	it('renders its text in the chosen tone', () => {
		render(Badge, { tone: 'success', children: html('<span>Connected</span>') });
		expect(screen.getByText('Connected').parentElement).toHaveClass('text-success');
	});
});

describe('Card', () => {
	it('shows a heading, its content and a footer', () => {
		render(Card, {
			title: 'Ollama',
			description: 'Local models',
			children: html('<p>body</p>'),
			footer: html('<button>Test</button>')
		});
		expect(screen.getByRole('heading', { name: 'Ollama' })).toBeInTheDocument();
		expect(screen.getByText('Local models')).toBeInTheDocument();
		expect(screen.getByText('body')).toBeInTheDocument();
		expect(screen.getByRole('button', { name: 'Test' })).toBeInTheDocument();
	});
});

describe('List', () => {
	it('renders labelled rows with their actions', () => {
		render(List, { label: 'Servers', children: html('<li aria-label="Basement">x</li>') });
		expect(screen.getByRole('list', { name: 'Servers' })).toBeInTheDocument();
		expect(screen.getByRole('listitem', { name: 'Basement' })).toBeInTheDocument();
	});

	it('gives each row a name and an actions area', () => {
		render(ListItem, {
			label: 'Basement',
			children: html('<span>Owner</span>'),
			actions: html('<button>Connect</button>')
		});
		const row = within(screen.getByRole('listitem', { name: 'Basement' }));
		expect(row.getByText('Owner')).toBeInTheDocument();
		expect(row.getByRole('button', { name: 'Connect' })).toBeInTheDocument();
	});
});

describe('Dialog', () => {
	it('renders nothing while closed', () => {
		render(Dialog, { title: 'Delete proposal?' });
		expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
	});

	it('shows its title, description and content while open, and closes on Escape', async () => {
		render(Dialog, {
			open: true,
			title: 'Delete proposal?',
			description: 'This cannot be undone.',
			children: html('<p>Five movies</p>')
		});
		const dialog = await screen.findByRole('dialog', { name: 'Delete proposal?' });
		expect(dialog).toHaveAccessibleDescription('This cannot be undone.');
		expect(within(dialog).getByText('Five movies')).toBeInTheDocument();
		await fireEvent.keyDown(document.activeElement ?? dialog, { key: 'Escape' });
		await vi.waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
	});

	it('has a close button', async () => {
		render(Dialog, { open: true, title: 'Test Claude' });
		const dialog = await screen.findByRole('dialog', { name: 'Test Claude' });
		await fireEvent.click(within(dialog).getByRole('button', { name: 'Close' }));
		await vi.waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
	});
});

describe('Sheet', () => {
	it('renders nothing while closed', () => {
		render(Sheet, { title: 'Conversations', children: html('<p>Heists</p>') });
		expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
	});

	it('shows its title and content while open, and closes with its button', async () => {
		render(Sheet, { open: true, title: 'Conversations', children: html('<p>Heists</p>') });
		const sheet = await screen.findByRole('dialog', { name: 'Conversations' });
		expect(within(sheet).getByText('Heists')).toBeInTheDocument();
		await fireEvent.click(within(sheet).getByRole('button', { name: 'Close' }));
		await vi.waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
	});
});

describe('toasts', () => {
	afterEach(() => {
		toasts.length = 0;
		vi.useRealTimers();
	});

	it('shows a toast and removes it after its time is up', async () => {
		vi.useFakeTimers();
		render(Toaster);
		toast('Collection applied', 'success', 3000);
		expect(await screen.findByText('Collection applied')).toBeInTheDocument();
		await vi.advanceTimersByTimeAsync(3000);
		expect(screen.queryByText('Collection applied')).not.toBeInTheDocument();
	});

	it('can be dismissed by hand', async () => {
		render(Toaster);
		toast('Saved');
		await fireEvent.click(await screen.findByRole('button', { name: 'Dismiss' }));
		expect(screen.queryByText('Saved')).not.toBeInTheDocument();
	});
});

describe('Field', () => {
	it('names its control with the label and shows a hint', () => {
		render(Field, { label: 'Name', hint: 'Shown in lists.', children: html('<input />') });
		expect(screen.getByLabelText('Name')).toBeInTheDocument();
		expect(screen.getByText('Shown in lists.')).toBeInTheDocument();
	});
});

describe('Select', () => {
	it('renders its options and takes select attributes', () => {
		render(Select, {
			'aria-label': 'Type',
			disabled: true,
			children: html('<option value="a">A</option>')
		});
		const select = screen.getByRole('combobox', { name: 'Type' });
		expect(select).toBeDisabled();
		expect(within(select).getByRole('option', { name: 'A' })).toBeInTheDocument();
	});
});

describe('Progress', () => {
	it('is a named progress bar with its value and range', () => {
		render(Progress, { label: 'Sync progress', value: 40, max: 125 });
		const bar = screen.getByRole('progressbar', { name: 'Sync progress' });
		expect(bar).toHaveAttribute('aria-valuenow', '40');
		expect(bar).toHaveAttribute('aria-valuemax', '125');
		expect(bar.firstElementChild).toHaveStyle({ width: '32%' });
	});

	it('shows an empty bar when the total is unknown', () => {
		render(Progress, { label: 'Sync progress', value: 0, max: 0 });
		expect(screen.getByRole('progressbar').firstElementChild).toHaveStyle({ width: '0%' });
	});
});
