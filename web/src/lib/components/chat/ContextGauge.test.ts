import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { describe, expect, it } from 'vitest';
import ContextGauge from './ContextGauge.svelte';
import type { ChatContext } from './context';

const context: ChatContext = {
	percent: 36,
	model: 'Qwen3 8B',
	window: 16384,
	windowSet: true,
	instructions: 1000,
	words: 172,
	tools: 909,
	room: 4737,
	reserved: 10647,
	titles: 0,
	wordsOnly: 0,
	dropped: 0
};

async function open(props: { usage: ChatContext; admin?: boolean; mediaType?: string }) {
	render(ContextGauge, props);
	await fireEvent.click(
		screen.getByRole('button', { name: `Context ${props.usage.percent}% full` })
	);
	await tick();
	return within(screen.getByRole('dialog', { name: 'Context' }));
}

describe('ContextGauge', () => {
	it('shows how full the chat is, quiet until it nears full', () => {
		const { unmount } = render(ContextGauge, { usage: context });
		const gauge = screen.getByRole('button', { name: 'Context 36% full' });
		expect(gauge).toHaveTextContent('36%');
		expect(gauge).toHaveClass('text-muted-fg');
		unmount();
		render(ContextGauge, { usage: { ...context, percent: 80 } });
		expect(screen.getByRole('button', { name: 'Context 80% full' })).toHaveClass('text-accent');
	});

	it('gives a person shares of the room, never tokens or the model', async () => {
		const panel = await open({ usage: context });
		const rows = panel
			.getAllByRole('listitem')
			.map((li) => li.textContent?.replace(/\s+/g, ' ').trim());
		expect(rows).toEqual([
			'Instructions and tools Sent with every message 17%',
			'Your messages and replies 3%',
			'Search results Details from its searches 16%',
			'Free 64%',
			'Kept for the next reply Its searches and answer'
		]);
		expect(panel.queryByText(/Qwen3 8B/)).toBeNull();
		expect(panel.queryByRole('link', { name: 'Settings › AI models' })).toBeNull();
		expect(panel.getByText(/older search results shrink to their titles first/)).toBeVisible();
	});

	it('gives an admin the tokens, the window and where to change it', async () => {
		const panel = await open({
			usage: { ...context, windowSet: false, window: 4096 },
			admin: true
		});
		expect(panel.getAllByRole('listitem')[0]).toHaveTextContent('1,000');
		expect(panel.getByText('Qwen3 8B · 4,096-token window, estimated')).toBeVisible();
		expect(
			panel.getByText(/no context window set, so Mithrandir assumes 4,096 tokens/)
		).toBeVisible();
		expect(panel.getByRole('link', { name: 'Settings › AI models' })).toHaveAttribute(
			'href',
			'/settings/models'
		);
	});

	it('says what a full chat gave up and offers a new chat', async () => {
		const panel = await open({
			usage: { ...context, percent: 100, titles: 1 },
			mediaType: 'show'
		});
		expect(panel.getByRole('status')).toHaveTextContent(
			'1 older search keeps only its titles. Mithrandir still knows which shows it showed you'
		);
		expect(panel.getByRole('link', { name: 'Start a new chat' })).toHaveAttribute('href', '/chat');
	});
});
