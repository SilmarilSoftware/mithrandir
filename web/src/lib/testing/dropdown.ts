import { fireEvent, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';

// Drives a Dropdown (ui/Dropdown.svelte) as a person would: open it, then
// pick an option. jsdom has no layout, so these use the events bits-ui
// listens to: a click with no pointer press opens the list, pointerup on an
// option picks it, and Escape closes it.

/** Opens the dropdown and returns its open list. */
export async function openDropdown(trigger: HTMLElement): Promise<HTMLElement> {
	if (trigger.getAttribute('aria-expanded') !== 'true') {
		await fireEvent.click(trigger);
		await tick();
	}
	const id = trigger.getAttribute('aria-controls');
	return (id && document.getElementById(id)) || screen.getByRole('listbox');
}

/** Closes the open dropdown with Escape. */
export async function closeDropdown(): Promise<void> {
	await fireEvent.keyDown(document.body, { key: 'Escape' });
	await tick();
}

/** The dropdown's option texts, in order, read from its list, spaces collapsed. */
export async function dropdownOptions(trigger: HTMLElement): Promise<string[]> {
	const wasOpen = trigger.getAttribute('aria-expanded') === 'true';
	const list = await openDropdown(trigger);
	const labels = within(list)
		.getAllByRole('option')
		.map((o) => (o.textContent ?? '').replace(/\s+/g, ' ').trim());
	if (!wasOpen) await closeDropdown();
	return labels;
}

/** Opens the dropdown and picks the option with this label. */
export async function pickOption(trigger: HTMLElement, label: string | RegExp): Promise<void> {
	const list = await openDropdown(trigger);
	await fireEvent.pointerUp(within(list).getByRole('option', { name: label }));
	await tick();
}
