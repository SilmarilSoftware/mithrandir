import { fireEvent, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';

// Drives a Dropdown (ui/Dropdown.svelte) as a person would: open it, then
// pick an option. jsdom has no layout, so these use the events bits-ui
// listens to: a click with no pointer press opens the list, and pointerup
// on an option picks it.

/** Opens the dropdown and returns its open list. */
export async function openDropdown(trigger: HTMLElement): Promise<HTMLElement> {
	if (trigger.getAttribute('aria-expanded') !== 'true') {
		await fireEvent.click(trigger);
		await tick();
	}
	return screen.getByRole('listbox');
}

/** The open list's option labels, in order. */
export async function dropdownOptions(trigger: HTMLElement): Promise<string[]> {
	const list = await openDropdown(trigger);
	return within(list)
		.getAllByRole('option')
		.map((o) => o.textContent?.trim() ?? '');
}

/** Opens the dropdown and picks the option with this label. */
export async function pickOption(trigger: HTMLElement, label: string | RegExp): Promise<void> {
	const list = await openDropdown(trigger);
	await fireEvent.pointerUp(within(list).getByRole('option', { name: label }));
	await tick();
}
