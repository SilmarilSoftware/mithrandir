import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import CopyLine from './CopyLine.svelte';

const endpoint = 'http://mithrandir.lan:8080/mcp';

function clipboard(writeText: (text: string) => Promise<void>) {
	Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
}

afterEach(() => {
	Reflect.deleteProperty(navigator, 'clipboard');
});

describe('CopyLine', () => {
	it('shows the text under its label and copies it', async () => {
		const writeText = vi.fn(async () => {});
		clipboard(writeText);
		render(CopyLine, { text: endpoint, label: 'MCP address' });
		expect(screen.getByLabelText('MCP address')).toHaveTextContent(endpoint);
		const button = screen.getByRole('button', { name: 'Copy mcp address' });
		expect(button).toHaveTextContent('Copy');

		await fireEvent.click(button);
		expect(writeText).toHaveBeenCalledWith(endpoint);
		await waitFor(() => expect(button).toHaveTextContent('Copied'));
	});

	it('keeps saying Copy when the browser refuses the clipboard', async () => {
		const writeText = vi.fn(async () => Promise.reject(new Error('insecure origin')));
		clipboard(writeText);
		render(CopyLine, { text: endpoint, label: 'MCP address' });
		const button = screen.getByRole('button', { name: 'Copy mcp address' });
		await fireEvent.click(button);
		await waitFor(() => expect(writeText).toHaveBeenCalled());
		expect(button).toHaveTextContent('Copy');
		expect(screen.getByLabelText('MCP address')).toHaveTextContent(endpoint);
	});

	it('says Copy again once the text changes', async () => {
		clipboard(vi.fn(async () => {}));
		const view = render(CopyLine, { text: 'mth_first', label: 'Token' });
		const button = screen.getByRole('button', { name: 'Copy token' });
		await fireEvent.click(button);
		await waitFor(() => expect(button).toHaveTextContent('Copied'));

		await view.rerender({ text: 'mth_second', label: 'Token' });
		expect(screen.getByLabelText('Token')).toHaveTextContent('mth_second');
		expect(button).toHaveTextContent('Copy');
	});
});
