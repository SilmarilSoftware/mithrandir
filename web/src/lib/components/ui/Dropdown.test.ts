import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { dropdownOptions, openDropdown, pickOption } from '#lib/testing/dropdown.ts';
import Dropdown from './Dropdown.svelte';

const options = [
	{ value: 'h', label: 'Every hour' },
	{ value: 'd', label: 'Every day', detail: 'At 3 AM' },
	{ value: 'w', label: 'Every week', disabled: true }
];

describe('Dropdown', () => {
	it('shows the picked option on its button and lists every option when opened', async () => {
		render(Dropdown, { label: 'Sync', value: 'd', options, onpick: () => {} });
		const button = screen.getByRole('combobox', { name: 'Sync' });
		expect(button).toHaveTextContent('Every day');
		expect(button).toHaveAttribute('aria-expanded', 'false');
		expect(await dropdownOptions(button)).toEqual([
			'Every hour',
			'Every day At 3 AM',
			'Every week'
		]);
		expect(button).toHaveAttribute('aria-expanded', 'false');
		const list = within(await openDropdown(button));
		expect(button).toHaveAttribute('aria-expanded', 'true');
		expect(list.getByRole('option', { name: /Every day/ })).toHaveAttribute(
			'aria-selected',
			'true'
		);
		expect(list.getByRole('option', { name: 'Every hour' })).toHaveAttribute(
			'aria-selected',
			'false'
		);
	});

	it('shows the placeholder while nothing is picked, or the text it is given', () => {
		const { unmount } = render(Dropdown, {
			label: 'Sync',
			value: '',
			options,
			placeholder: 'Pick one',
			onpick: () => {}
		});
		expect(screen.getByRole('combobox', { name: 'Sync' })).toHaveTextContent('Pick one');
		unmount();
		render(Dropdown, { label: 'Sync', value: 'h', options, shown: 'Hourly', onpick: () => {} });
		expect(screen.getByRole('combobox', { name: 'Sync' })).toHaveTextContent('Hourly');
	});

	it('reports a new pick, not the current one or a disabled one', async () => {
		const onpick = vi.fn();
		render(Dropdown, { label: 'Sync', value: 'd', options, onpick });
		const button = screen.getByRole('combobox', { name: 'Sync' });
		await pickOption(button, /Every day/);
		await pickOption(button, 'Every week');
		expect(onpick).not.toHaveBeenCalled();
		await pickOption(button, 'Every hour');
		expect(onpick).toHaveBeenCalledExactlyOnceWith('h');
	});

	it('heads each group with its name', async () => {
		render(Dropdown, {
			label: 'Model',
			value: '',
			groups: [
				{ heading: 'Chat models', options: [{ value: 'a', label: 'qwen3:8b' }] },
				{ heading: 'Embedding models', options: [{ value: 'b', label: 'nomic-embed-text' }] }
			],
			onpick: () => {}
		});
		const list = within(await openDropdown(screen.getByRole('combobox', { name: 'Model' })));
		expect(list.getByRole('group', { name: 'Chat models' })).toHaveTextContent('qwen3:8b');
		expect(list.getByRole('group', { name: 'Embedding models' })).toHaveTextContent(
			'nomic-embed-text'
		);
	});

	it('does not open while disabled, and carries a description', async () => {
		render(Dropdown, {
			label: 'Sync',
			value: 'h',
			options,
			description: '3 servers',
			disabled: true,
			onpick: () => {}
		});
		const button = screen.getByRole('combobox', { name: 'Sync' });
		expect(button).toBeDisabled();
		expect(button).toHaveAccessibleDescription('3 servers');
		await fireEvent.click(button);
		expect(screen.queryByRole('listbox')).toBeNull();
	});
});
