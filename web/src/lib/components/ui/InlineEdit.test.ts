import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import InlineEdit from './InlineEdit.svelte';

const setup = (over: Record<string, unknown> = {}) => {
	const props = { label: 'Title', value: 'Alien', onsave: vi.fn(async () => true), ...over };
	render(InlineEdit, props);
	return { onsave: props.onsave, input: screen.getByRole('textbox', { name: props.label }) };
};

describe('InlineEdit', () => {
	it('saves a changed value when Enter is pressed or the field is left', async () => {
		const { onsave, input } = setup();
		await fireEvent.input(input, { target: { value: '  Alien films ' } });
		await fireEvent.keyDown(input, { key: 'Enter' });
		await fireEvent.blur(input);
		expect(onsave).toHaveBeenCalledExactlyOnceWith('Alien films');
	});

	it('saves nothing when the value is unchanged, and Escape puts the old text back', async () => {
		const { onsave, input } = setup();
		await fireEvent.blur(input);
		await fireEvent.input(input, { target: { value: 'Oops' } });
		await fireEvent.keyDown(input, { key: 'Escape' });
		await fireEvent.blur(input);
		expect(input).toHaveValue('Alien');
		expect(onsave).not.toHaveBeenCalled();
	});

	it('refuses an empty required value and reverts a refused save', async () => {
		const { onsave, input } = setup({ required: true, onsave: vi.fn(async () => false) });
		await fireEvent.input(input, { target: { value: ' ' } });
		await fireEvent.blur(input);
		expect(onsave).not.toHaveBeenCalled();
		expect(input).toHaveValue('Alien');

		await fireEvent.input(input, { target: { value: 'Aliens' } });
		await fireEvent.blur(input);
		expect(onsave).toHaveBeenCalledWith('Aliens');
		await vi.waitFor(() => expect(input).toHaveValue('Alien'));
	});

	it('lets an optional value be cleared', async () => {
		const { onsave, input } = setup({ label: 'Description', value: 'Old' });
		await fireEvent.input(input, { target: { value: '' } });
		await fireEvent.blur(input);
		expect(onsave).toHaveBeenCalledWith('');
	});
});
