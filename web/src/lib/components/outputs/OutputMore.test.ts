import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import OutputMore from './OutputMore.svelte';

// jsdom lays nothing out, so each test gives the button a place on a
// 1000×800 screen and the menu a size of 192×100.
const screenSize = { width: 1000, height: 800 };
const menuSize = { width: 192, height: 100 };

function buttonAt(left: number, top: number) {
	vi.spyOn(HTMLButtonElement.prototype, 'getBoundingClientRect').mockReturnValue(
		DOMRect.fromRect({ x: left, y: top, width: 36, height: 36 })
	);
}

async function open() {
	render(OutputMore, {
		label: 'More for Movies',
		actions: [{ label: 'Auto-categorize', onselect: vi.fn() }]
	});
	await fireEvent.click(screen.getByRole('button', { name: 'More for Movies' }));
	return screen.getByRole('group', { name: 'More for Movies' });
}

beforeEach(() => {
	vi.stubGlobal('innerWidth', screenSize.width);
	vi.stubGlobal('innerHeight', screenSize.height);
	vi.spyOn(HTMLElement.prototype, 'offsetWidth', 'get').mockReturnValue(menuSize.width);
	vi.spyOn(HTMLElement.prototype, 'offsetHeight', 'get').mockReturnValue(menuSize.height);
});
afterEach(() => {
	vi.unstubAllGlobals();
	vi.restoreAllMocks();
});

describe('OutputMore', () => {
	it('is fixed to the screen, so a card that clips its overflow cannot cut it off', async () => {
		buttonAt(900, 100);
		const menu = await open();
		expect(menu).toHaveClass('fixed');
	});

	it('opens under the button, lined up with its right edge', async () => {
		buttonAt(900, 100);
		const menu = await open();
		expect(menu.style.top).toBe('144px');
		expect(menu.style.left).toBe(`${936 - 192}px`);
	});

	it('opens upward when there is no room below the button', async () => {
		buttonAt(900, 720);
		const menu = await open();
		expect(menu.style.top).toBe(`${720 - 8 - 100}px`);
	});

	it('lines up with the left edge of a button near the left of the screen', async () => {
		buttonAt(16, 100);
		const menu = await open();
		expect(menu.style.left).toBe('16px');
	});

	it('stays on a narrow screen', async () => {
		vi.stubGlobal('innerWidth', 200);
		buttonAt(100, 100);
		const menu = await open();
		expect(menu.style.left).toBe('8px');
	});
});
