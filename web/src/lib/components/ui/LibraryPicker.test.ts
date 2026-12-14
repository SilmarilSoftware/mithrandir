import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { dropdownOptions, openDropdown, pickOption } from '#lib/testing/dropdown.ts';
import LibraryPicker from './LibraryPicker.svelte';

const choicetv = [
	{ id: 'a', title: 'Anime Movies', serverName: 'choicetv' },
	{ id: 'b', title: 'Movies', serverName: 'choicetv' }
];
const jvision = { id: 'c', title: 'Movies', serverName: 'JVision' };

describe('LibraryPicker', () => {
	it('lists one server’s libraries by title and reports a pick', async () => {
		const onpick = vi.fn();
		render(LibraryPicker, { libraries: choicetv, value: 'a', label: 'Library', onpick });
		const picker = screen.getByRole('combobox', { name: 'Library' });
		expect(picker).toHaveTextContent('Anime Movies');
		expect(await dropdownOptions(picker)).toEqual(['Anime Movies', 'Movies']);
		expect(within(screen.getByRole('listbox')).queryAllByRole('group')).toHaveLength(0);
		await pickOption(picker, 'Movies');
		expect(onpick).toHaveBeenCalledWith('b');
	});

	it('does not report the library that is already picked', async () => {
		const onpick = vi.fn();
		render(LibraryPicker, { libraries: choicetv, value: 'a', label: 'Library', onpick });
		await pickOption(screen.getByRole('combobox', { name: 'Library' }), 'Anime Movies');
		expect(onpick).not.toHaveBeenCalled();
	});

	it('groups libraries by server and names the server of the picked one', async () => {
		render(LibraryPicker, {
			libraries: [...choicetv, jvision],
			value: 'c',
			label: 'Library',
			onpick: () => {}
		});
		const picker = screen.getByRole('combobox', { name: 'Library' });
		expect(picker).toHaveTextContent('Movies · JVision');
		const list = within(await openDropdown(picker));
		const groups = list.getAllByRole('group');
		expect(groups).toHaveLength(2);
		expect(
			within(list.getByRole('group', { name: 'choicetv' })).getAllByRole('option')
		).toHaveLength(2);
		const jv = within(list.getByRole('group', { name: 'JVision' })).getByRole('option');
		expect(jv).toHaveTextContent('Movies');
		expect(jv).toHaveAttribute('aria-selected', 'true');
	});

	it('marks the picked library in the open list', async () => {
		render(LibraryPicker, { libraries: choicetv, value: 'b', label: 'Library', onpick: () => {} });
		const list = await openDropdown(screen.getByRole('combobox', { name: 'Library' }));
		expect(within(list).getByRole('option', { name: 'Movies' })).toHaveAttribute(
			'aria-selected',
			'true'
		);
		expect(within(list).getByRole('option', { name: 'Anime Movies' })).toHaveAttribute(
			'aria-selected',
			'false'
		);
	});

	it('shows a detail beside the picked library', () => {
		render(LibraryPicker, {
			libraries: choicetv,
			value: 'b',
			label: 'Library',
			detail: '21 films',
			onpick: () => {}
		});
		expect(screen.getByRole('combobox', { name: 'Library' })).toHaveTextContent(
			'Movies · 21 films'
		);
	});

	it('offers an all option that shows while nothing is picked', async () => {
		render(LibraryPicker, {
			libraries: [...choicetv, jvision],
			value: '',
			label: 'Library',
			all: 'All libraries',
			onpick: () => {}
		});
		const picker = screen.getByRole('combobox', { name: 'Library' });
		expect(picker).toHaveTextContent('All libraries');
		expect((await dropdownOptions(picker))[0]).toBe('All libraries');
	});

	it('shows the only library’s name without a dropdown', () => {
		render(LibraryPicker, { libraries: [jvision], value: 'c', label: 'Library', onpick: () => {} });
		expect(screen.queryByRole('combobox')).toBeNull();
		expect(screen.getByText('Movies')).toBeInTheDocument();
	});
});
