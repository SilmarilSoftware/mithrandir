import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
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
		const select = screen.getByRole('combobox', { name: 'Library' });
		expect(within(select).queryAllByRole('group')).toHaveLength(0);
		expect(
			within(select)
				.getAllByRole('option')
				.map((o) => o.textContent)
		).toEqual(['Anime Movies', 'Movies']);
		await fireEvent.change(select, { target: { value: 'b' } });
		expect(onpick).toHaveBeenCalledWith('b');
	});

	it('groups libraries by server and names the server of the picked one', () => {
		render(LibraryPicker, {
			libraries: [...choicetv, jvision],
			value: 'c',
			label: 'Library',
			onpick: () => {}
		});
		const select = screen.getByRole('combobox', { name: 'Library' });
		const groups = within(select).getAllByRole('group');
		expect(groups.map((g) => g.getAttribute('label'))).toEqual(['choicetv', 'JVision']);
		expect(within(groups[1]).getByRole('option')).toHaveTextContent('Movies');
		expect(select.parentElement).toHaveTextContent('Movies · JVision');
	});

	it('offers an all option that shows while nothing is picked', () => {
		render(LibraryPicker, {
			libraries: [...choicetv, jvision],
			value: '',
			label: 'Library',
			all: 'All libraries',
			onpick: () => {}
		});
		const select = screen.getByRole('combobox', { name: 'Library' });
		expect(within(select).getAllByRole('option')[0]).toHaveTextContent('All libraries');
		expect(select.parentElement).toHaveTextContent('All libraries');
	});

	it('shows the only library’s name without a dropdown', () => {
		render(LibraryPicker, { libraries: [jvision], value: 'c', label: 'Library', onpick: () => {} });
		expect(screen.queryByRole('combobox')).toBeNull();
		expect(screen.getByText('Movies')).toBeInTheDocument();
	});
});
